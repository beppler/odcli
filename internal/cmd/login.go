package cmd

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"
	"go.beppler.dev.br/odcli/internal/auth"
)

func newLoginCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Sign in to Microsoft Graph with the device code flow",
		Long: `Sign in to Microsoft Graph with the device code flow.

A public client application registration is required. Enable "Allow public
client flows" for the app and grant it the delegated Files.ReadWrite.All
permission. See the README for the full setup instructions.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientID := opts.clientIDValue()
			if clientID == "" {
				// Reuse the client ID from a previous login if one is available.
				if path, err := opts.credentialsPath(); err == nil {
					if cached, _ := auth.LoadToken(path); cached != nil {
						clientID = cached.ClientID
					}
				}
			}
			if clientID == "" {
				return fmt.Errorf("an application client ID is required: pass --client-id or set ONEDRIVE_CLIENT_ID")
			}

			ctx := cmd.Context()
			code, err := auth.RequestDeviceCode(ctx, http.DefaultClient, opts.loginURL, opts.tenant, clientID, opts.scope)
			if err != nil {
				return err
			}

			out := cmd.ErrOrStderr()
			if code.Message != "" {
				fmt.Fprintln(out, code.Message)
			} else {
				fmt.Fprintf(out, "To sign in, open %s and enter the code %s.\n", code.VerificationURI, code.UserCode)
			}
			fmt.Fprintln(out, "Waiting for sign-in to complete...")

			token, err := auth.PollDeviceCode(ctx, http.DefaultClient, opts.loginURL, opts.tenant, clientID, code)
			if err != nil {
				return err
			}
			token.ClientID = clientID
			token.Tenant = opts.tenant
			token.Scope = opts.scope

			path, err := opts.credentialsPath()
			if err != nil {
				return err
			}
			if err := auth.SaveToken(path, token); err != nil {
				return fmt.Errorf("save credentials: %w", err)
			}

			fmt.Fprintf(out, "Signed in. Credentials saved to %s (expires %s).\n", path, tokenExpiry(token))
			return nil
		},
	}
}

func newLogoutCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove cached credentials",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := opts.credentialsPath()
			if err != nil {
				return err
			}
			if err := auth.RemoveToken(path); err != nil {
				return err
			}
			fmt.Fprintln(cmd.ErrOrStderr(), "Signed out.")
			return nil
		},
	}
}
