package delete

import (
	"context"
	"fmt"
	"time"

	"github.com/MakeNowJust/heredoc"
	"github.com/spf13/cobra"

	ispb "github.com/input-stream/cli/build/stack/inputstream/v1beta1"
	"github.com/input-stream/cli/pkg/config"
)

func NewCmds() []*cobra.Command {
	return []*cobra.Command{
		deleteInputCmd(),
	}
}

func deleteInputCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete --id [id]",
		Short: "Delete an input",
		Long: heredoc.Doc(`
		`),
		Example: heredoc.Doc(`
			# Delete by ID
			$ istream input delete --id 50286c35-5c15-4d11-8989-da82237453fb
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := config.GetConfig(cmd)
			client, err := cfg.GetInputsClient(cmd)
			if err != nil {
				return err
			}

			ctx, cancel := cfg.GetClientCallContext(time.Second * 5)
			defer cancel()

			return runDelete(ctx, client, cmd)
		},
	}

	flags := cmd.Flags()
	flags.String("id", "", "[optional] ID")

	return cmd
}

func runDelete(ctx context.Context, client ispb.InputsClient, cmd *cobra.Command) error {
	id, _ := cmd.Flags().GetString("id")
	_, err := client.RemoveInput(ctx, &ispb.RemoveInputRequest{
		Id: id,
	})
	if err != nil {
		return fmt.Errorf("removing input: %w", err)
	}
	cmd.Println("Successfully removed:", id)
	return nil
}
