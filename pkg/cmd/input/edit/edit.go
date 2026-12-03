package edit

import (
	"context"
	"fmt"
	"internal/singleflight"
	"io/ioutil"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/MakeNowJust/heredoc"
	"github.com/fsnotify/fsnotify"
	"github.com/skratchdot/open-golang/open"
	"github.com/spf13/cobra"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	ispb "github.com/input-stream/cli/build/stack/inputstream/v1beta1"
	"github.com/input-stream/cli/pkg/config"
	"github.com/input-stream/cli/pkg/debounce"
	"github.com/input-stream/cli/pkg/fswatcher"
)

type cancellableContextFunc func(deadline time.Duration) (context.Context, context.CancelFunc)

func NewCmds() []*cobra.Command {
	return []*cobra.Command{
		editInputCmd(),
	}
}

func editInputCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edit --id [id] --title [title] --login [login] --owner [owner]",
		Short: "Edit an input",
		Long: heredoc.Doc(`
		`),
		Example: heredoc.Doc(`
			# Edit by ID
			$ istream input edit --id 50286c35-5c15-4d11-8989-da82237453fb
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := config.GetConfig(cmd)
			client, err := cfg.GetInputsClient(cmd)
			if err != nil {
				return err
			}

			return runEdit(cfg.GetClientCallContext, client, cmd)
		},
	}

	flags := cmd.Flags()
	flags.String("id", "", "[optional] ID")
	flags.String("title", "", "[optional] Title")
	flags.String("login", "", "[optional] Login Name")
	flags.String("owner", "", "[optional] Owner Name")
	flags.String("editor", "code", "[optional] Editor command")
	flags.Bool("launch", true, "[optional] whether to launch editor")
	flags.Bool("open", true, "[optional] whether to open browser tab")
	flags.Bool("watch", true, "[optional] whether to watch for file changes")
	flags.Duration("debounce", 100*time.Millisecond, "Debounce duration")

	return cmd
}

func runEdit(ctxFn cancellableContextFunc, client ispb.InputsClient, cmd *cobra.Command) error {
	id, _ := cmd.Flags().GetString("id")
	title, _ := cmd.Flags().GetString("title")
	owner, _ := cmd.Flags().GetString("owner")
	login, _ := cmd.Flags().GetString("login")
	editor, _ := cmd.Flags().GetString("editor")
	launch, _ := cmd.Flags().GetBool("launch")
	watch, _ := cmd.Flags().GetBool("watch")
	wantOpen, _ := cmd.Flags().GetBool("open")
	debounce, _ := cmd.Flags().GetDuration("debounce")

	if id == "" && title == "" {
		return status.Errorf(codes.InvalidArgument, "--id or --title is required")
	}

	filter := &ispb.InputFilterOptions{
		Id:        id,
		TitleSlug: title,
		Owner:     owner,
		Login:     login,
	}
	ctx, cancel := ctxFn(time.Second * 5)
	defer cancel()

	input, err := client.GetInput(ctx, &ispb.GetInputRequest{
		Filter: filter,
		Mask: &fieldmaskpb.FieldMask{
			Paths: []string{"content"},
		},
	})

	if err != nil {
		return fmt.Errorf("getting input: %w", err)
	}
	if input == nil {
		return fmt.Errorf("not found: %+v", filter)
	}

	baseDir, _ := cmd.Flags().GetString("base-dir")
	if baseDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return fmt.Errorf("finding user config dir: %w", err)
		}
		baseDir = filepath.Join(dir, "stream", "input")
	}

	dirname := filepath.Join(baseDir, input.Id)
	filename := filepath.Join(dirname, "main.md")

	if err := os.MkdirAll(dirname, 0755); err != nil {
		return fmt.Errorf("creating edit directory: %w", err)
	}

	content := input.GetContent()
	if content == nil {
		return fmt.Errorf("content not found: %+v", input)
	}

	switch t := content.Value.(type) {
	case *ispb.InputContent_ShortPost:
		if err := ioutil.WriteFile(filename, []byte(t.ShortPost.Markdown), os.ModePerm); err != nil {
			return err
		}
		log.Println("wrote:", filename)
	default:
		return fmt.Errorf("unsupported edit type %T", t)
	}

	if launch {
		process := exec.Command(editor, filepath.Dir(filename))
		process.Stdout = os.Stdout
		process.Stderr = os.Stderr
		process.Stdin = os.Stdin
		if err := process.Run(); err != nil {
			return err
		}
	}

	if wantOpen {
		url := fmt.Sprintf("https://input.stream/@%s/%s/watch", input.Owner, input.Id)
		if err := open.Start(url); err != nil {
			log.Printf("[warning]: failed to open %q: %v", url, err)
		}
	}

	if watch {

		watcher, err := fswatcher.NewWatcher()
		if err != nil {
			return fmt.Errorf("creating watcher: %w", err)
		}
		if err := watcher.UpdateAll([]string{dirname}); err != nil {
			return fmt.Errorf("updating watcher: %w", err)
		}
		log.Println("watching:", dirname)

		events := watcher.Events()

		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

		updater := newUpdater(ctxFn, client, input, content, filename, debounce)

	loop:
		for {
			select {
			case evt := <-events:
				// log.Printf("got event: %+v", evt)
				if evt.Op.Has(fsnotify.Write) && evt.Name == filename {
					log.Printf("got write event: %+v", evt)
					markdown, err := ioutil.ReadFile(filename)
					if err != nil {
						return fmt.Errorf("reading file: %w", err)
					}
					if err := updater.update(string(markdown)); err != nil {
						return err
					}
				} else {
					log.Printf("skipping event: %+v", evt)
				}
			case <-sigs:
				break loop
			}
		}

	}

	return nil
}

type updater struct {
	client    ispb.InputsClient
	ctx       cancellableContextFunc
	input     *ispb.Input
	content   *ispb.InputContent
	single    *singleflight.Group
	filename  string
	debouncer func(func())
	wg        sync.WaitGroup
	err       error
}

func newUpdater(
	ctx cancellableContextFunc,
	client ispb.InputsClient,
	input *ispb.Input,
	content *ispb.InputContent,
	filename string,
	debounceAfter time.Duration,
) *updater {
	return &updater{
		ctx:       ctx,
		client:    client,
		input:     input,
		content:   content,
		filename:  filename,
		single:    &singleflight.Group{},
		debouncer: debounce.New(debounceAfter),
	}
}

func (u *updater) update(markdown string) error {
	u.content.GetShortPost().Markdown = string(markdown)
	u.wg.Add(1)
	u.debouncer(u.updateInternal)
	return u.err
}

func (u *updater) updateInternal() {
	result, err, _ := u.single.Do(u.input.Id, func() (any, error) {
		ctx, cancel := u.ctx(time.Second * 30)
		defer cancel()
		if resp, err := u.client.UpdateInput(ctx, &ispb.UpdateInputRequest{
			Input: u.input,
			Mask: &fieldmaskpb.FieldMask{
				Paths: []string{"content"},
			},
		}); err != nil {
			return nil, err
		} else {
			return resp.Input, nil
		}
	})
	if err != nil {
		u.err = fmt.Errorf("failed to update <%s>: %w", u.filename, err)
	} else {
		newInput := result.(*ispb.Input)
		log.Println("updated:", newInput.Title, newInput.Subtitle)
		// u.input = newInput
	}
}
