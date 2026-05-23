package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	screenWidth   = 720
	screenHeight  = 1280
	loopDuration  = 24.0
	targetFPS     = 60
	bytesPerPixel = 4
)

var shaderSrc = []byte(`//kage:unit pixels
package main

var Time float
var Resolution vec2
var LoopProgress float

const PI = 3.14159265359
const TWO_PI = 6.28318530718

func rot(p vec2, a float) vec2 {
	s := sin(a)
	c := cos(a)
	return vec2(p.x*c-p.y*s, p.x*s+p.y*c)
}

func hash(p vec2) float {
	q := vec2(dot(p, vec2(127.1, 311.7)), dot(p, vec2(269.5, 183.3)))
	return fract(sin(q.x+q.y) * 43758.5453)
}

func evaluateScene(p vec3) float {
	p.z -= Time * 12.0
	
	p.xy = rot(p.xy, p.z*0.03+sin(LoopProgress*TWO_PI)*0.1)

	p.xy = abs(p.xy)
	if p.x < p.y {
		tmp := p.x
		p.x = p.y
		p.y = tmp
	}
	p.xy = abs(p.xy)

	spacing := 8.0
	p.z = p.z - spacing*floor(p.z/spacing) - spacing*0.5

	shaft := 5.0 - p.x 
	ribs := abs(p.z) - 1.2
	distance := max(shaft, -ribs)

	p2 := p
	p2.xy -= vec2(2.5, 0.0)
	monolith := max(abs(p2.x)-0.4, abs(p2.y)-1.5)
	
	return min(distance, monolith)
}

func calculateNormal(p vec3) vec3 {
	e := vec2(0.01, 0.0)
	return normalize(vec3(
		evaluateScene(p+e.xyy)-evaluateScene(p-e.xyy),
		evaluateScene(p+e.yxy)-evaluateScene(p-e.yxy),
		evaluateScene(p+e.yyx)-evaluateScene(p-e.yyx),
	))
}

func Fragment(position vec4, texCoord vec2, color vec4) vec4 {
	uv := (position.xy - 0.5*Resolution.xy) / Resolution.y
	
	rayOrigin := vec3(0.0, 0.0, 0.0)
	
	rayOrigin.x += sin(LoopProgress*TWO_PI*2.0) * 1.2
	rayOrigin.y += cos(LoopProgress*TWO_PI*1.0) * 1.2
	
	rayDirection := normalize(vec3(uv, 1.0))
	
	rayDirection.xy = rot(rayDirection.xy, sin(LoopProgress*TWO_PI*1.0)*0.15)
	rayDirection.xz = rot(rayDirection.xz, cos(LoopProgress*TWO_PI*1.0)*0.1)

	rayTravel := 0.0
	maxDistance := 120.0
	sceneDistance := 0.0
	
	for i := 0; i < 90; i++ {
		p := rayOrigin + rayDirection*rayTravel
		sceneDistance = evaluateScene(p)
		if sceneDistance < 0.002 || rayTravel > maxDistance { 
			break 
		}
		rayTravel += sceneDistance
	}

	paperColor := vec3(0.98, 0.97, 0.95)
	inkColor := vec3(0.04, 0.04, 0.05)
	finalColor := paperColor

	if rayTravel < maxDistance {
		p := rayOrigin + rayDirection*rayTravel
		normal := calculateNormal(p)
		
		lightDirection := normalize(vec3(0.8, 0.5, -1.0))
		diffuse := max(dot(normal, lightDirection), 0.0)
		
		ambientOcclusion := clamp(rayTravel/maxDistance, 0.0, 1.0)
		shade := diffuse * (1.0 - ambientOcclusion*0.8)
		
		hatchScale := 1.2
		sx := position.x
		sy := position.y
		
		hatch := 1.0 
		
		if shade < 0.7 && sin((sx+sy)*hatchScale) < 0.0 { hatch = 0.0 }
		if shade < 0.4 && sin((sx-sy)*hatchScale) < 0.0 { hatch = 0.0 }
		if shade < 0.15 && sin(sx*hatchScale*1.5) < 0.0 { hatch = 0.0 }
		
		rimLight := 1.0 - max(dot(normal, -rayDirection), 0.0)
		if rimLight > 0.85 { hatch = 0.0 } 

		finalColor = mix(inkColor, paperColor, hatch)
	}
	
	fogFactor := 1.0 - exp(-0.003*rayTravel*rayTravel)
	finalColor = mix(finalColor, paperColor, clamp(fogFactor, 0.0, 1.0))
	
	scanline := sin(position.y * 1.5)
	if scanline > 0.8 {
		finalColor *= 0.85
	}
	
	noiseOffset := vec2(sin(LoopProgress*TWO_PI), cos(LoopProgress*TWO_PI)) * 100.0
	grainAmount := hash(position.xy + noiseOffset)
	finalColor -= grainAmount * 0.08
	
	lensDistance := length(uv)
	vignette := smoothstep(1.3, 0.4, lensDistance)
	finalColor *= vignette

	return vec4(finalColor, 1.0)
}
`)

var shader *ebiten.Shader

func init() {
	var err error
	shader, err = ebiten.NewShader(shaderSrc)
	if err != nil {
		panic(err)
	}
}

type App struct {
	mode         int
	currentFrame int
	totalFrames  int
	currentTime  float32
	ffmpegPipe   io.WriteCloser
	pixelBuffer  []byte
}

func (a *App) Update() error {
	if a.mode == 0 {
		a.currentTime += 1.0 / float32(targetFPS)
		return nil
	}

	if a.currentFrame >= a.totalFrames {
		return ebiten.Termination
	}

	return nil
}

func (a *App) Draw(screen *ebiten.Image) {
	if a.mode == 1 {
		a.currentTime = float32(a.currentFrame) / float32(targetFPS)
	}

	loopProgress := float32(math.Mod(float64(a.currentTime), loopDuration)) / float32(loopDuration)

	opts := &ebiten.DrawRectShaderOptions{
		Uniforms: map[string]any{
			"Time":         a.currentTime,
			"LoopProgress": loopProgress,
			"Resolution":   []float32{float32(screenWidth), float32(screenHeight)},
		},
	}

	screen.DrawRectShader(screenWidth, screenHeight, shader, opts)

	if a.mode == 1 && a.currentFrame < a.totalFrames {
		screen.ReadPixels(a.pixelBuffer)
		if _, err := a.ffmpegPipe.Write(a.pixelBuffer); err != nil {
			panic(err)
		}

		percentComplete := float64(a.currentFrame+1) / float64(a.totalFrames) * 100
		progressBars := int(percentComplete / 2)
		fmt.Printf("\r  [%s%s] %.0f%% (%d/%d)", strings.Repeat("█", progressBars), strings.Repeat("░", 50-progressBars), percentComplete, a.currentFrame+1, a.totalFrames)

		a.currentFrame++
	}
}

func (a *App) Layout(outsideWidth, outsideHeight int) (int, int) {
	return screenWidth, screenHeight
}

func runExport() {
	totalFrames := int(loopDuration*targetFPS) + 1
	fmt.Printf("Starting Render Export to ProRes: %d frames at %d FPS...\n", totalFrames, targetFPS)

	outputFileName := "output.mov"
	ffmpegCmd := exec.Command("ffmpeg",
		"-y",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", screenWidth, screenHeight),
		"-r", fmt.Sprintf("%d", targetFPS),
		"-i", "-",
		"-c:v", "prores_ks",
		"-profile:v", "3",
		"-pix_fmt", "yuv422p10le",
		outputFileName,
	)

	pipe, err := ffmpegCmd.StdinPipe()
	if err != nil {
		panic(err)
	}

	var stderrBuffer bytes.Buffer
	ffmpegCmd.Stderr = &stderrBuffer

	if err := ffmpegCmd.Start(); err != nil {
		panic(err)
	}

	ebiten.SetVsyncEnabled(false)
	ebiten.SetWindowSize(screenWidth, screenHeight)
	ebiten.SetWindowTitle("GPU Raymarched Abyss - Exporting")

	app := &App{
		mode:        1,
		totalFrames: totalFrames,
		ffmpegPipe:  pipe,
		pixelBuffer: make([]byte, screenWidth*screenHeight*bytesPerPixel),
	}

	startTime := time.Now()

	if err := ebiten.RunGame(app); err != nil && err != ebiten.Termination {
		panic(err)
	}

	fmt.Println("\n  Renderer complete. Finalizing video encoding...")
	pipe.Close()
	ffmpegCmd.Wait()

	elapsedSeconds := time.Since(startTime).Seconds()
	fmt.Printf("  ✓ %s\n  Completed in %.2f seconds\n", outputFileName, elapsedSeconds)
}

func runRealtime() {
	ebiten.SetWindowSize(screenWidth, screenHeight)
	ebiten.SetWindowTitle("SHY impossible spiral")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)

	app := &App{
		mode: 0,
	}

	if err := ebiten.RunGame(app); err != nil {
		panic(err)
	}
}

func main() {
	exportFlag := flag.Bool("export", false, "Export perfect loop to 720p lossless ProRes video")
	flag.Parse()

	if *exportFlag {
		runExport()
		return
	}

	runRealtime()
}
