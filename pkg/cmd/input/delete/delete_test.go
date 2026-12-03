package delete

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/mock"

	ispb "github.com/input-stream/cli/build/stack/inputstream/v1beta1"
	"github.com/input-stream/cli/mocks"
	"github.com/input-stream/cli/pkg/test"
)

func TestRunGet(t *testing.T) {
	for name, tc := range map[string]struct {
		id   string
		want string
	}{
		"degenerate": {
			want: "Successfully removed: \n",
		},
		"success": {
			id:   "abc123",
			want: "Successfully removed: \n", // TODO(pcj): fix this lame test
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			client := mocks.NewInputsClient(t)
			client.
				On("RemoveInput", mock.Anything, mock.Anything).
				Return(&ispb.RemoveInputResponse{}, nil)
			cmd := test.GetRootCmdWithSubCommands(deleteInputCmd())
			viper.Set("id", tc.id)
			err := runDelete(ctx, client, cmd)
			if err != nil {
				t.Fatal(err)
			}
			stdOut := cmd.OutOrStdout().(*bytes.Buffer).String()
			if diff := cmp.Diff(tc.want, stdOut); diff != "" {
				t.Errorf("(-want,+got): %s", diff)
			}
		})
	}
}
