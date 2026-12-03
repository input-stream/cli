package edit

import (
	"bytes"
	"context"
	"testing"

	"github.com/MakeNowJust/heredoc"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc"

	ispb "github.com/input-stream/cli/build/stack/inputstream/v1beta1"
	"github.com/input-stream/cli/mocks"
	"github.com/input-stream/cli/pkg/config"
	"github.com/input-stream/cli/pkg/test"
)

func TestRunEdit(t *testing.T) {
	for name, tc := range map[string]struct {
		args    []string
		input   *ispb.Input
		wantErr string
		want    string
	}{
		"degenerate": {
			want: heredoc.Doc(`Usage:
				   [command]
				
				Available Commands:
				  completion  Generate the autocompletion script for the specified shell
				  edit        Edit an input
				  help        Help about any command
				
				Flags:
				      --app string   app name
				  -h, --help         help for this command
				
				Use " [command] --help" for more information about a command.
			`),
		},
		"edit subcommand without --id returns an error": {
			args:    []string{"edit"},
			wantErr: "rpc error: code = InvalidArgument desc = --id or --title is required",
		},
		"edit subcommand with unknown --id causes NotFound error": {
			args:    []string{"edit", "--id", "xxx"},
			wantErr: "getting input: rpc error: code = NotFound desc = record not found",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			conn, err := test.StartGRPCServerLocally(ctx, func(server *grpc.Server) {
				ispb.RegisterInputsServer(server, mockInputsService)
			})
			if err != nil {
				t.Fatal(err)
			}
			config.SetLocalGRPCClientConn(conn)

			client := mocks.NewInputsClient(t)
			client.
				On("GetInput", mock.Anything, mock.Anything).
				Maybe().
				Return(tc.input, nil)
			cmd := test.GetRootCmdWithSubCommands(editInputCmd())
			cmd.SetArgs(tc.args)
			var gotErr string
			if err := cmd.Execute(); err != nil {
				gotErr = err.Error()
			}
			if diff := cmp.Diff(tc.wantErr, gotErr); diff != "" {
				t.Errorf("error (-want,+got): %s", diff)
			}
			if tc.wantErr != "" {
				return
			}
			stdOut := cmd.OutOrStdout().(*bytes.Buffer).String()
			if diff := cmp.Diff(tc.want, stdOut); diff != "" {
				t.Errorf("stdout (-want,+got): %s", diff)
			}
		})
	}
}
