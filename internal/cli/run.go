package cli

import (
	"fmt"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/config"
	"github.com/7Lavero/darkguardian/internal/trace"
	"github.com/spf13/cobra"
)

func newRunCmd(app *App) *cobra.Command {
	var seedFlag int64
	var configPath, out string
	var includeLocal bool
	cmd := &cobra.Command{
		Use:   "run -- <commande> [args...]",
		Short: "Run a command behind the chaos proxy",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			seed := seedFlag
			switch {
			case cmd.Flags().Changed("seed"):
			case cfg.Defaults.Seed != nil:
				seed = *cfg.Defaults.Seed
			default:
				seed, err = randomSeed()
				if err != nil {
					return err
				}
			}
			fmt.Printf("[DG] seed=%d\n", seed)
			decider, err := chaos.NewRandom(cfg, seed)
			if err != nil {
				return err
			}
			res, err := executeOnce(cmd.Context(), execOptions{
				command:      args,
				decider:      decider,
				seed:         seed,
				configPath:   configPath,
				includeLocal: includeLocal,
				log:          defaultLog,
			})
			if err != nil {
				return err
			}
			app.ExitCode = res.Result.ExitCode
			if res.Result.StartErr != nil {
				return res.Result.StartErr
			}
			if res.Result.ExitCode != 0 {
				if out == "" {
					out = trace.DefaultOut
				}
				return saveFailure(res.Trace, out)
			}
			return nil
		},
	}
	cmd.Flags().Int64Var(&seedFlag, "seed", 0, "PRNG seed (random if omitted and not set in config)")
	cmd.Flags().StringVar(&configPath, "config", config.DefaultFileName, "path to darkguardian.yaml")
	cmd.Flags().StringVar(&out, "out", "", "trace output path (default .dg-trace.json on failure)")
	cmd.Flags().BoolVar(&includeLocal, "include-local", false, "route loopback hosts through the proxy instead of adding them to NO_PROXY")
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func defaultLog(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
}
