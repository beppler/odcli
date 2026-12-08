package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"go.beppler.dev.br/odcli/internal/graph"
)

func newDownloadCmd(opts *options) *cobra.Command {
	var output string

	cmd := &cobra.Command{
		Use:   "download <share-url>",
		Short: "Download a file from a OneDrive sharing link",
		Long: `Download a file from a OneDrive sharing link.

The link must be a sharing URL for a single file (for example a 1drv.ms or
sharepoint.com link). If -o is omitted, the file is saved under the name
stored in OneDrive. Use "-o -" to write the file to standard output.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			client, err := opts.graphClient(ctx)
			if err != nil {
				return err
			}

			item, err := client.ResolveShare(ctx, args[0])
			if err != nil {
				return friendlyError(err)
			}
			if item.IsFolder() {
				return fmt.Errorf("the sharing link points to a folder, not a file")
			}

			name := item.DisplayName()
			if name == "" {
				name = "download"
			}
			// Never let a server-supplied name escape the target directory.
			safeName := filepath.Base(name)
			if safeName == "." || safeName == ".." || safeName == string(filepath.Separator) {
				safeName = "download"
			}

			destination := output
			if destination == "" {
				destination = safeName
			}

			if destination == "-" {
				n, err := client.Download(ctx, args[0], item, cmd.OutOrStdout())
				if err != nil {
					return friendlyError(err)
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "Downloaded %s (%s) to stdout.\n", name, formatBytes(n))
				return nil
			}

			if info, err := os.Stat(destination); err == nil && info.IsDir() {
				destination = filepath.Join(destination, safeName)
			}

			n, err := downloadToFile(ctx, client, args[0], item, destination)
			if err != nil {
				return friendlyError(err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Downloaded %s (%s) to %s.\n", name, formatBytes(n), destination)
			return nil
		},
	}

	cmd.Flags().StringVarP(&output, "output", "o", "", `Output file path, or "-" for stdout (default: the remote file name)`)
	return cmd
}

func downloadToFile(ctx context.Context, client *graph.Client, shareURL string, item *graph.DriveItem, path string) (int64, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".part-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	n, err := client.Download(ctx, shareURL, item, tmp)
	if err != nil {
		tmp.Close()
		return n, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return n, err
	}
	if err := tmp.Close(); err != nil {
		return n, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return n, err
	}

	if err := os.Rename(tmpName, path); err != nil {
		// On platforms where rename cannot replace an existing file, remove
		// the destination and try once more.
		if removeErr := os.Remove(path); removeErr != nil {
			return n, err
		}
		if err := os.Rename(tmpName, path); err != nil {
			return n, err
		}
	}
	return n, nil
}
