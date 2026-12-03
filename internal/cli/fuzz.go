package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/config"
	"github.com/7Lavero/darkguardian/internal/trace"
	"github.com/spf13/cobra"
)

type fuzzFailure struct {
	seed  int64
	trace *trace.Trace
}

func newFuzzCmd(app *App) *cobra.Command {
	var runs, concurrency int
	var configPath, out string
	var keepGoing, includeLocal bool
	cmd := &cobra.Command{
		Use:   "fuzz [--runs N] [--concurrency N] -- <commande> [args...]",
		Short: "Run the command with many seeds and capture failing traces",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if runs <= 0 {
				return fmt.Errorf("--runs must be > 0")
			}
			if concurrency <= 0 {
				concurrency = 1
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			base := int64(0)
			if cfg.Defaults.Seed != nil {
				base = *cfg.Defaults.Seed
			} else {
				base, err = randomSeed()
				if err != nil {
					return err
				}
			}
			fmt.Printf("[DG] fuzz base seed=%d runs=%d concurrency=%d\n", base, runs, concurrency)

			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			sem := make(chan struct{}, concurrency)
			var wg sync.WaitGroup
			var mu sync.Mutex
			failures := []fuzzFailure{}
			toolErrs := []error{}

			for i := 0; i < runs; i++ {
				mu.Lock()
				stop := !keepGoing && len(failures) > 0
				mu.Unlock()
				if stop {
					break
				}
				seed := base + int64(i)
				sem <- struct{}{}
				wg.Add(1)
				go func(index int, seed int64) {
					defer wg.Done()
					defer func() { <-sem }()
					decider, err := chaos.NewRandom(cfg, seed)
					if err != nil {
						mu.Lock()
						toolErrs = append(toolErrs, err)
						mu.Unlock()
						return
					}
					fmt.Printf("[DG] fuzz %d/%d seed=%d\n", index+1, runs, seed)
					res, err := executeOnce(ctx, execOptions{
						command:      args,
						decider:      decider,
						seed:         seed,
						configPath:   configPath,
						includeLocal: includeLocal,
						log:          nil,
					})
					if err != nil || res.Result.StartErr != nil {
						mu.Lock()
						if err != nil {
							toolErrs = append(toolErrs, err)
						} else {
							toolErrs = append(toolErrs, res.Result.StartErr)
						}
						mu.Unlock()
						return
					}
					if res.Result.ExitCode != 0 && ctx.Err() == nil {
						mu.Lock()
						failures = append(failures, fuzzFailure{seed: seed, trace: res.Trace})
						if !keepGoing {
							cancel()
						}
						mu.Unlock()
					}
				}(i, seed)
			}
			wg.Wait()

			if len(toolErrs) > 0 {
				return toolErrs[0]
			}
			if len(failures) == 0 {
				fmt.Printf("[DG] fuzz: no failure in %d run(s)\n", runs)
				return nil
			}
			sort.Slice(failures, func(i, j int) bool { return failures[i].seed < failures[j].seed })
			seeds := make([]string, 0, len(failures))
			for _, f := range failures {
				seeds = append(seeds, fmt.Sprintf("%d", f.seed))
			}
			fmt.Printf("[DG] fuzz: %d failure(s), seeds: %s\n", len(failures), strings.Join(seeds, ", "))

			path := out
			if path == "" {
				path = trace.DefaultOut
			}
			ext := filepath.Ext(path)
			stem := strings.TrimSuffix(path, ext)
			for i, f := range failures {
				p := path
				if i > 0 {
					p = fmt.Sprintf("%s-%d%s", stem, f.seed, ext)
				}
				if err := trace.Save(p, f.trace); err != nil {
					return err
				}
				fmt.Printf("[DG] trace for seed %d saved to %s (replay: dg replay %s)\n", f.seed, p, shellQuote(p))
			}
			app.ExitCode = 1
			return nil
		},
	}
	cmd.Flags().IntVar(&runs, "runs", 20, "number of seeds to try")
	cmd.Flags().IntVar(&concurrency, "concurrency", 1, "number of runs in parallel")
	cmd.Flags().StringVar(&configPath, "config", config.DefaultFileName, "path to darkguardian.yaml")
	cmd.Flags().StringVar(&out, "out", "", "trace output path (default .dg-trace.json)")
	cmd.Flags().BoolVar(&keepGoing, "keep-going", false, "collect all failing seeds instead of stopping at the first one")
	cmd.Flags().BoolVar(&includeLocal, "include-local", false, "route loopback hosts through the proxy instead of adding them to NO_PROXY")
	cmd.Flags().SetInterspersed(false)
	return cmd
}
