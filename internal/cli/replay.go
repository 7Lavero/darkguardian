package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/trace"
	"github.com/spf13/cobra"
)

func newReplayCmd(app *App) *cobra.Command {
	var shrink, includeLocal bool
	cmd := &cobra.Command{
		Use:   "replay [--shrink] <trace.json>",
		Short: "Replay a recorded trace deterministically, optionally shrinking it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := args[0]
			t, err := trace.Load(path)
			if err != nil {
				return err
			}
			includeLocal = includeLocal || t.IncludeLocal
			fmt.Printf("[DG] replay seed=%d command=%s\n", t.Seed, shellQuote(strings.Join(t.Command, " ")))

			if !shrink {
				decider := chaos.NewReplay(t, trace.AllFaults(t))
				res, err := executeOnce(cmd.Context(), execOptions{
					command:      t.Command,
					decider:      decider,
					seed:         t.Seed,
					configPath:   t.ConfigPath,
					includeLocal: includeLocal,
					log:          defaultLog,
				})
				if err != nil {
					return err
				}
				printWarnings(decider.Warnings())
				if res.Result.StartErr != nil {
					return res.Result.StartErr
				}
				app.ExitCode = res.Result.ExitCode
				return nil
			}

			all := t.FaultIDs()
			if len(all) == 0 {
				return fmt.Errorf("trace %s contains no injected faults to shrink", path)
			}
			attempts := 0
			test := func(ids []string) bool {
				attempts++
				keep := map[string]bool{}
				for _, id := range ids {
					keep[id] = true
				}
				decider := chaos.NewReplay(t, keep)
				fmt.Printf("[DG] shrink #%d: testing %d fault(s)\n", attempts, len(ids))
				res, err := executeOnce(cmd.Context(), execOptions{
					command:      t.Command,
					decider:      decider,
					seed:         t.Seed,
					configPath:   t.ConfigPath,
					includeLocal: includeLocal,
					log:          nil,
				})
				if err != nil || res.Result.StartErr != nil {
					return false
				}
				return res.Result.ExitCode != 0
			}
			minimal, calls, err := trace.Shrink(all, test)
			if err != nil {
				return err
			}
			keep := map[string]bool{}
			for _, id := range minimal {
				keep[id] = true
			}
			minPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".min.json"
			minTrace := t.WithSubset(keep)
			minTrace.ExitCode = t.ExitCode
			if err := trace.Save(minPath, minTrace); err != nil {
				return err
			}
			fmt.Printf("[DG] reduced %d -> %d fault(s) in %d replay(s)\n", len(all), len(minimal), calls)
			fmt.Printf("[DG] minimal trace saved to %s\n", minPath)
			fmt.Printf("[DG] replay with: dg replay %s\n", shellQuote(minPath))

			decider := chaos.NewReplay(t, keep)
			res, err := executeOnce(cmd.Context(), execOptions{
				command:      t.Command,
				decider:      decider,
				seed:         t.Seed,
				configPath:   t.ConfigPath,
				includeLocal: includeLocal,
				log:          defaultLog,
			})
			if err != nil {
				return err
			}
			printWarnings(decider.Warnings())
			if res.Result.StartErr != nil {
				return res.Result.StartErr
			}
			app.ExitCode = res.Result.ExitCode
			return nil
		},
	}
	cmd.Flags().BoolVar(&shrink, "shrink", false, "reduce the trace to a minimal failing subset (ddmin)")
	cmd.Flags().BoolVar(&includeLocal, "include-local", false, "route loopback hosts through the proxy instead of adding them to NO_PROXY")
	return cmd
}
