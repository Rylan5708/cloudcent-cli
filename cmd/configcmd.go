package cmd

import (
	"fmt"

	"github.com/OverloadBlitz/cloudcent-cli/internal/api"
	"github.com/OverloadBlitz/cloudcent-cli/internal/config"
	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Show where CloudCent keeps its files and which API it calls",
	RunE:  runConfig,
}

func runConfig(cmd *cobra.Command, args []string) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	metadata, _ := config.MetadataGzPath()
	cache, _ := config.DBPath()

	fmt.Printf("API:          %s (no key needed)\n", api.APIBaseURL)
	fmt.Printf("Data dir:     %s\n", dir)
	fmt.Printf("Metadata:     %s\n", metadata)
	fmt.Printf("Cache:        %s\n", cache)
	return nil
}
