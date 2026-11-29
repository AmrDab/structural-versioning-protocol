// Command svp is the reference implementation of the Structural Versioning Protocol, enforcement level 1.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/AmrDab/structural-versioning-protocol/internal/report"
)

var (
	rootDir string
	asJSON  bool
)

// exitError carries an exit code without printing anything further.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

func emit(v any, text string) {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
		return
	}
	fmt.Print(text)
}

func main() {
	root := &cobra.Command{
		Use:   "svp",
		Short: "Structural Versioning Protocol: validate where a change is allowed to land",
		Long: "svp validates git changes against the structural contract in svp.yaml:\n" +
			"component ownership, locks, grants, dependency boundaries and component visibility.\n\n" +
			"This is " + report.LevelNotice + ".",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&rootDir, "root", ".", "directory that holds svp.yaml")
	root.PersistentFlags().BoolVar(&asJSON, "json", false, "print machine-readable JSON")
	root.AddCommand(initCmd(), validateCmd(), statusCmd(), diffCmd(), graphCmd(), lockCmd(), unlockCmd(),
		featureCmd(), versionCmd(), exportCmd())

	if err := root.Execute(); err != nil {
		var ee exitError
		if errors.As(err, &ee) {
			os.Exit(ee.code)
		}
		if asJSON {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
		}
		fmt.Fprintln(os.Stderr, "svp: "+err.Error())
		os.Exit(2)
	}
}
