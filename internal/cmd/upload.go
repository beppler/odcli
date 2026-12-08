package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"go.beppler.dev.br/odcli/internal/graph"
)

func newUploadCmd(opts *options) *cobra.Command {
	var (
		remoteName string
		ifExists   string
	)

	cmd := &cobra.Command{
		Use:   "upload <share-url> <local-file>",
		Short: "Upload or replace a file through a OneDrive sharing link",
		Long: `Upload a file to a OneDrive shared folder.

The sharing link must allow editing. If the link points to a folder, the file
is added to that folder. If it points to a file, that file's contents are
replaced. Files up to 4 MiB are uploaded in one request; larger files use a
resumable upload session.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if ifExists != "replace" && ifExists != "rename" && ifExists != "fail" {
				return fmt.Errorf("invalid --if-exists value %q: use replace, rename, or fail", ifExists)
			}

			if info, err := os.Stat(args[1]); err != nil {
				return err
			} else if info.IsDir() {
				return fmt.Errorf("%s is a directory", args[1])
			}

			ctx := cmd.Context()
			client, err := opts.graphClient(ctx)
			if err != nil {
				return err
			}

			item, err := client.ResolveShare(ctx, args[0])
			if err != nil {
				return friendlyError(err)
			}

			var uploaded *graph.DriveItem
			switch {
			case item.IsFolder():
				driveID, folderID, err := item.UploadFolder()
				if err != nil {
					return err
				}

				name := remoteName
				if name == "" {
					name = filepath.Base(args[1])
				}
				uploaded, err = client.UploadFile(ctx, driveID, folderID, name, args[1], ifExists)
				if err != nil {
					return friendlyError(err)
				}

			case item.IsFile():
				if remoteName != "" && remoteName != item.DisplayName() {
					return fmt.Errorf("--name cannot be used when the sharing link points to a file")
				}
				driveID, itemID, err := item.ReplaceTarget()
				if err != nil {
					return err
				}
				uploaded, err = client.ReplaceFile(ctx, driveID, itemID, item.DisplayName(), args[1])
				if err != nil {
					return friendlyError(err)
				}

			default:
				return fmt.Errorf("the sharing link does not point to a file or folder")
			}

			fmt.Fprintf(cmd.ErrOrStderr(), "Uploaded %s (%s) to OneDrive.\n", uploaded.Name, formatBytes(uploaded.Size))
			return nil
		},
	}

	cmd.Flags().StringVar(&remoteName, "name", "", "Remote file name (default: the local file name)")
	cmd.Flags().StringVar(&ifExists, "if-exists", "replace", "Behavior if the file exists in a shared folder: replace, rename, or fail")
	return cmd
}
