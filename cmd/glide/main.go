// Command glide runs the same engine as the desktop app, with explicit
// opt-ins for model sharing and live control.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"glide/internal/agent"
	"glide/internal/buildinfo"
	"glide/internal/model"
	"glide/internal/native"
	"glide/internal/practice"
	"glide/internal/sheet"
)

const help = `Glide · a window-scoped voice and screen agent

  glide demo                              Try the offline packing list
  glide demo --model NAME                 Use a local Ollama vision model on it
  glide models                            Find installed Ollama vision models
  glide windows                           List available windows
  glide sheet [--total]                   Verify a selected Calc table over local standard input
  glide run --window ID --task "scroll down"
  glide run --window ID --task "Which page is open?" --mode ask --model NAME --share
  glide --version                         Print the release version
  glide doctor                            Check platform and key availability

Real windows start in guide mode. Use --mode review --control for live
input with per-action approval. Hold Escape to stop. Use "run -h" for flags.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := execute(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Glide:", err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, help)
		return nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(out, help)
		return nil
	case "version", "--version":
		fmt.Fprintln(out, "Glide", buildinfo.Version)
		return nil
	case "sheet":
		if len(args) > 2 || len(args) == 2 && args[1] != "--total" {
			return errors.New("use glide sheet [--total] with the Calc adapter")
		}
		return sheet.Serve(ctx, in, out, len(args) == 2)
	case "doctor":
		fmt.Fprintf(out, "Glide %s · %s/%s · %s\n", buildinfo.Version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		fmt.Fprintf(out, "Desktop backend: %t\n", runtime.GOOS == "windows" || runtime.GOOS == "darwin")
		for _, k := range []string{"openai", "anthropic", "openrouter", "gemini"} {
			fmt.Fprintf(out, "%-12s key present: %t\n", k, model.HasKey(k))
		}
		fmt.Fprintln(out, "No screen or microphone accessed. Use 'models' for a local Ollama check.")
		return nil
	case "models":
		names, err := model.Installed(ctx, "")
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(out, "No local vision models reported.")
		}
		for _, name := range names {
			fmt.Fprintln(out, name)
		}
		return nil
	case "windows":
		list, err := native.Windows(ctx)
		if err != nil {
			return err
		}
		for _, w := range list {
			fmt.Fprintf(out, "%s  %q\n", w.ID, w.Title)
		}
		return nil
	case "demo", "run":
	default:
		return errors.New("unknown command. Use glide help")
	}
	demo := args[0] == "demo"
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(out)
	task := fs.String("task", "", "one request, e.g. “Pack my camera”")
	modelName := fs.String("model", "", "vision model ID")
	kind := fs.String("provider", "ollama", "ollama, compatible, openai, anthropic, openrouter or gemini")
	base := fs.String("base", os.Getenv("GLIDE_BASE_URL"), "Ollama URL or compatible API root including /v1")
	steps := fs.Int("steps", 10, "maximum 1–30 planning rounds")
	edge := fs.Int("edge", agent.DefaultEdge, "long edge in pixels, 640–2048")
	win := fs.String("window", "", "window ID from glide windows")
	defaultMode := agent.Guide
	if demo {
		defaultMode = agent.Review
	}
	mode := fs.String("mode", string(defaultMode), "ask (answers only), guide, review or assist (local navigation)")
	control := fs.Bool("control", false, "allow input in review or assist mode")
	share := fs.Bool("share", false, "send the request and selected window to the chosen model")
	voiceFile := fs.String("voice-file", "", "16 kHz mono PCM16 WAV, up to 20 seconds")
	voiceKind := fs.String("voice", "local", "local (Whisper server) or system (Windows installed speech engine)")
	voiceURL := fs.String("voice-base", model.WhisperBase, "local Whisper API root including /v1")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional argument. Use --task for requests")
	}
	if *voiceFile != "" {
		if *task != "" {
			return errors.New("choose either --task or --voice-file")
		}
		if *voiceKind != "local" && !(*voiceKind == "system" && runtime.GOOS == "windows") {
			return errors.New("use --voice local, or --voice system on Windows")
		}
		f, err := os.Open(*voiceFile)
		if err != nil {
			return err
		}
		audio, err := io.ReadAll(io.LimitReader(f, model.MaxAudio+1))
		f.Close()
		if err != nil {
			return err
		}
		*task, err = model.Transcribe(ctx, model.Voice{Kind: *voiceKind, Base: *voiceURL}, audio)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Transcript: %q\n", *task)
	}
	if demo && *task == "" {
		*task = "Pack the camera"
	}
	if !agent.CleanText(*task, agent.MaxTask) {
		return errors.New("enter a one-line --task or use --voice-file")
	}
	commands, err := agent.Commands(*task, agent.Mode(*mode))
	instant := len(commands) > 0
	if err != nil {
		return err
	}
	var target agent.Target
	var planner agent.Planner
	if !instant && *modelName != "" {
		p, err := model.New(model.Config{Kind: *kind, Model: *modelName, Base: *base})
		if err != nil {
			return err
		}
		if !*share && !(demo && *kind == "ollama") {
			return fmt.Errorf("use --share to send the request and image to %s", p.Destination())
		}
		fmt.Fprintf(out, "Vision · %s · %s\n", *modelName, p.Destination())
		planner = p
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if demo {
		if *win != "" || *control {
			return errors.New("demo uses the practice list only")
		}
		list := practice.New()
		target = list
		if planner == nil {
			planner = list
		}
		fmt.Fprintln(out, "Practice · Kyoto packing list · simulated input")
	} else {
		if *win == "" {
			return errors.New("choose a --window ID from glide windows")
		}
		if !instant && planner == nil {
			return agent.ErrNoPlanner
		}
		live := *mode == "review" || *mode == "assist"
		if !live && *mode != "guide" && *mode != "ask" || live != *control {
			return errors.New("use --mode guide or ask without control, or explicitly pair --control with --mode review or assist")
		}
		w, err := native.Open(ctx, *win)
		if err != nil {
			return err
		}
		defer w.Close()
		target = w
		fmt.Fprintf(out, "Window · %q · %s\n", w.Title, *mode)
		if live {
			unwatch, err := native.WatchStop(ctx, cancel)
			if err != nil {
				return err
			}
			defer unwatch()
			fmt.Fprintln(out, "Hold Escape to stop. Coordinates run from 0 to 1000 on each axis.")
		}
	}
	reader := bufio.NewReader(in)
	hooks := agent.Hooks{
		Notify: func(e agent.Event) {
			switch e.Stage {
			case "refresh":
				fmt.Fprintln(out, "Small change in the window. Previous approval discarded. Check the current window.")
			case "replan":
				fmt.Fprintln(out, "Window changed. Previous approval discarded. Requesting a fresh proposal.")
			case "suggested", "applied", "waiting":
				if e.Stage == "suggested" {
					showChanges(out, e)
				}
				fmt.Fprintf(out, "%02d  %-10s  %s\n", e.Step, e.Stage, e.Action)
			}
		},
		Confirm: func(ctx context.Context, e agent.Event) bool {
			if demo {
				return true
			}
			if e.LocalSteps > 1 {
				fmt.Fprintf(out, "Step %d of %d. ", e.Step, e.LocalSteps)
			}
			showChanges(out, e)
			if e.Scope {
				fmt.Fprint(out, "Accept this plan? Each input still requires approval. Type yes to continue > ")
			} else {
				fmt.Fprintf(out, "Apply %s to this window? Type yes to approve > ", e.Action)
			}
			reply := make(chan bool, 1)
			go func() { line, err := reader.ReadString('\n'); reply <- err == nil && strings.TrimSpace(line) == "yes" }()
			select {
			case <-ctx.Done():
				return false
			case <-time.After(time.Minute):
				return false
			case ok := <-reply:
				return ok
			}
		},
	}
	res, err := agent.Run(ctx, target, planner, *task, agent.Options{Mode: agent.Mode(*mode), Steps: *steps, Edge: *edge, Replan: true}, hooks)
	offlineAnswer := demo && *modelName == "" && res.State == "unverified" && res.Stats.Applied == 0
	if res.Message != "" && res.State != "suggested" {
		if res.State == "unverified" && !offlineAnswer {
			fmt.Fprint(out, "Unverified response · ")
		} else if res.PlannerReply && *modelName != "" {
			fmt.Fprint(out, "Model response · ")
		}
		fmt.Fprintln(out, res.Message)
	}
	s := res.Stats
	if list, ok := target.(*practice.List); ok && s.Applied > 0 {
		fmt.Fprintln(out, list.Summary())
	}
	fmt.Fprintf(out, "%d ms · %d ms to first proposal · %d captures (%d reused) · %d actions · %d planner calls (%d ms) · %d verified changes · %d refreshed approvals · %d replans\n", s.ElapsedMS, s.ReadyMS, s.Captures, s.Reused, s.Applied, s.Requests, s.PlanMS, s.Verified, s.Refreshes, s.Replans)
	if res.State == "unverified" && !offlineAnswer {
		return errors.New("the model's response needs independent verification")
	}
	return err
}

func showChanges(out io.Writer, e agent.Event) {
	if e.Source == "vision" {
		fmt.Fprint(out, "Visual estimate. ")
	}
	for i, c := range e.Changes {
		state := "off"
		if c.On {
			state = "on"
		}
		fmt.Fprintf(out, "%d. %q → %s\n", i+1, c.Label, state)
	}
	if e.Continue {
		fmt.Fprintln(out, "The planner will review the result for further steps.")
	}
	if e.Index != 0 && !e.Scope {
		fmt.Fprintf(out, "Change %d of %d. ", e.Index, len(e.Changes))
	}
	if e.Label != "" {
		fmt.Fprintf(out, "Control %q (%s). ", e.Label, e.Source)
	}
}
