package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/OverloadBlitz/cloudcent-cli/internal/api"
	"github.com/spf13/cobra"
)

var metadataCmd = &cobra.Command{
	Use:   "metadata",
	Short: "Manage pricing metadata",
}

var metadataRefreshCmd = &cobra.Command{
	Use:   "refresh",
	Short: "Download latest pricing metadata from server",
	RunE:  runMetadataRefresh,
}

var metadataStatsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Show metadata statistics",
	RunE:  runMetadataStats,
}

func init() {
	metadataCmd.AddCommand(metadataRefreshCmd, metadataStatsCmd)
}

func runMetadataRefresh(cmd *cobra.Command, args []string) error {
	client := api.New()

	fmt.Println("Downloading metadata…")
	if err := client.DownloadMetadataGz(); err != nil {
		return err
	}
	fmt.Println("Metadata downloaded successfully.")
	return nil
}

func runMetadataStats(cmd *cobra.Command, args []string) error {
	meta, err := api.LoadMetadataFromFile()
	if err != nil {
		return err
	}

	providers := make([]string, 0, len(meta.ProviderRegions))
	regions := 0
	for p, regs := range meta.ProviderRegions {
		providers = append(providers, fmt.Sprintf("%s %d", p, len(regs)))
		regions += len(regs)
	}
	sort.Strings(providers)
	fmt.Printf("Providers:       %d (%s)\n", len(meta.ProviderRegions), strings.Join(providers, ", "))
	fmt.Printf("Regions:         %d\n", regions)
	fmt.Printf("Pulumi types:    %d priced, %d free\n", len(meta.PulumiResources), len(meta.FreeTypes))
	return nil
}
