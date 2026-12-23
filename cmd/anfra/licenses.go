package main

import (
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/licenses"
)

// newLicensesCmd prints the third-party notices of this anfra's target:
// anfra's own, anfra-canal's and anfra-node's.
func newLicensesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "licenses",
		Short: "Show the licenses of the third-party code inside anfra",
		Long: "Show the licenses of the third-party code inside anfra and its sidecars, anfra-canal and\n" +
			"anfra-node: a line for each project, then each one's license in full.",
		Example: "  anfra licenses | more",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			text, ok := licenses.Text()
			if !ok {
				return errors.New("this anfra was built without its third-party notices; a released anfra has them")
			}
			_, err := io.WriteString(cmd.OutOrStdout(), text)
			return err
		},
	}
	markArtifactOutput(cmd, "its text")
	return cmd
}
