package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// initCmd stays so scripts that still run `cloudcent init` keep working.
var initCmd = &cobra.Command{
	Use:        "init",
	Short:      "No longer needed: the CloudCent API takes no key",
	Hidden:     true,
	Deprecated: "the CloudCent API no longer needs a key; run `cloudcent metadata refresh` instead",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("Nothing to do: CloudCent no longer needs an API key.")
		return nil
	},
}
