// Command bench generates a reproducible, desktop-free microbenchmark.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"image"
	"os"
	"runtime"
	"sort"
	"time"

	"glide/internal/agent"
	"glide/internal/practice"
)

const trials = 9

var sink int

func measure(n int, run func() int) int64 {
	times := make([]int64, 0, trials)
	for i := -1; i < trials; i++ {
		t := time.Now()
		for range n {
			sink += run()
		}
		if i >= 0 {
			times = append(times, time.Since(t).Nanoseconds()/int64(n))
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	return times[trials/2]
}
func frame(img *image.RGBA) *agent.Frame {
	f, err := agent.NewFrame(img, img.Bounds())
	if err != nil {
		panic(err)
	}
	return f
}
func main() {
	output := flag.String("fixture", "", "write synthetic RGBA to this path")
	flag.Parse()
	original, err := practice.New().Capture(context.Background(), 1280)
	if err != nil {
		panic(err)
	}
	img := original.Pixels()
	if *output != "" {
		if err := os.WriteFile(*output, img.Pix, 0600); err != nil {
			panic(err)
		}
	}
	other := image.NewRGBA(img.Bounds())
	copy(other.Pix, img.Pix)
	f2 := frame(other)
	results := map[string]int64{}
	results["scroll_intent"] = measure(100000, func() int {
		commands, err := agent.LocalCommands("scroll down")
		if err != nil || len(commands) != 1 || commands[0].Op != "scroll" {
			panic("invalid intent")
		}
		return commands[0].Amount
	})
	results["two_local_steps"] = measure(30000, func() int {
		commands, err := agent.LocalCommands("Click Camera then click Headphones")
		if err != nil || len(commands) != 2 || commands[1].Text != "Headphones" {
			panic("invalid sequence")
		}
		return len(commands)
	})
	results["parse_click"] = measure(60000, func() int {
		a, err := agent.Parse("click 500 500")
		if err != nil {
			panic(err)
		}
		return a.X
	})
	results["unchanged"] = measure(250, func() int {
		if !original.Equal(f2) {
			panic("frames differ")
		}
		return 1
	})
	compress := func(f *agent.Frame) int {
		text, err := f.Base64JPEG()
		if err != nil {
			panic(err)
		}
		return len(text)
	}
	results["jpeg_base64"] = measure(24, func() int { return compress(frame(img)) })
	results["one_new_seven_same"] = measure(18, func() int {
		f := frame(img)
		size := compress(f)
		for range 7 {
			if !f.Equal(f2) {
				panic("frames differ")
			}
		}
		return size
	})
	inverse := image.NewRGBA(img.Bounds())
	for i, v := range img.Pix {
		if i%4 == 3 {
			inverse.Pix[i] = 255
		} else {
			inverse.Pix[i] = ^v
		}
	}
	results["eight_changing"] = measure(4, func() int {
		var last *agent.Frame
		var sum int
		for i := range 8 {
			pixels := img
			if i%2 != 0 {
				pixels = inverse
			}
			f := frame(pixels)
			if f.Equal(last) {
				panic("identical frames")
			}
			sum += compress(f)
			last = f
		}
		return sum
	})
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"version": runtime.Version(), "arch": runtime.GOARCH, "os": runtime.GOOS,
		"width": img.Rect.Dx(), "height": img.Rect.Dy(), "quality": agent.Quality, "trials": trials,
		"encoded_size": compress(original), "median_ns": results,
	})
	runtime.KeepAlive(sink)
}
