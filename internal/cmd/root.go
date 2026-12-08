// Package cmd implements the odcli command tree.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/spf13/cobra"
	"go.beppler.dev.br/odcli/internal/auth"
	"go.beppler.dev.br/odcli/internal/graph"
)

const (
	defaultGraphURL = "https://graph.microsoft.com/v1.0"
	defaultLoginURL = "https://login.microsoftonline.com"
	defaultScope    = auth.DefaultScope
)

type options struct {
	token     string
	tokenFile string
	graphURL  string
	loginURL  string
	tenant    string
	clientID  string
	scope     string
	verbose   bool
}

// Execute runs the CLI with the given context.
func Execute(ctx context.Context) error {
	return newRootCmd().ExecuteContext(ctx)
}

func newRootCmd() *cobra.Command {
	opts := &options{}

	root := &cobra.Command{
		Use:           "odcli",
		Short:         "Download and upload files through OneDrive sharing links",
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	flags := root.PersistentFlags()
	flags.StringVar(&opts.token, "token", "", "Microsoft Graph access token (default: $ONEDRIVE_TOKEN or stored login)")
	flags.StringVar(&opts.tokenFile, "token-file", "", "Path to the cached credentials file")
	flags.StringVar(&opts.graphURL, "graph-url", defaultGraphURL, "Microsoft Graph base URL")
	flags.StringVar(&opts.loginURL, "login-url", defaultLoginURL, "Microsoft identity platform base URL")
	flags.StringVar(&opts.tenant, "tenant", "consumers", `Sign-in tenant: "consumers" for personal Microsoft accounts, "organizations" or a tenant ID for work or school accounts`)
	flags.StringVar(&opts.clientID, "client-id", "", "Application (client) ID used for device-code sign-in")
	flags.StringVar(&opts.scope, "scope", defaultScope, "OAuth scopes used for sign-in")
	flags.BoolVarP(&opts.verbose, "verbose", "v", false, "Print HTTP requests made against Microsoft Graph")

	root.AddCommand(
		newLoginCmd(opts),
		newLogoutCmd(opts),
		newDownloadCmd(opts),
		newUploadCmd(opts),
	)

	return root
}

func (o *options) credentialsPath() (string, error) {
	if o.tokenFile != "" {
		return o.tokenFile, nil
	}
	return auth.DefaultTokenPath()
}

// accessToken returns the token to use, in order of precedence:
// --token, $ONEDRIVE_TOKEN, the cached login, and finally a refresh of the
// cached login.
func (o *options) accessToken(ctx context.Context) (string, error) {
	if o.token != "" {
		return o.token, nil
	}
	if token := os.Getenv("ONEDRIVE_TOKEN"); token != "" {
		return token, nil
	}

	path, err := o.credentialsPath()
	if err != nil {
		return "", err
	}

	cached, err := auth.LoadToken(path)
	if err != nil {
		return "", fmt.Errorf("read credentials: %w", err)
	}
	if cached == nil {
		return "", fmt.Errorf("not signed in: run \"odcli login --client-id <app-id>\", pass --token, or set ONEDRIVE_TOKEN")
	}
	if cached.Valid() {
		return cached.AccessToken, nil
	}
	if cached.RefreshToken == "" || cached.ClientID == "" {
		return "", fmt.Errorf("stored credentials have expired: run \"odcli login\" again")
	}

	tenant := cached.Tenant
	if tenant == "" {
		tenant = o.tenant
	}
	scope := cached.Scope
	if scope == "" {
		scope = o.scope
	}

	refreshed, err := auth.RefreshToken(ctx, http.DefaultClient, o.loginURL, tenant, cached.ClientID, cached.RefreshToken, scope)
	if err != nil {
		return "", fmt.Errorf("refresh credentials: %w", err)
	}
	if refreshed.RefreshToken == "" {
		// Some responses only rotate the access token.
		refreshed.RefreshToken = cached.RefreshToken
	}
	refreshed.ClientID = cached.ClientID
	refreshed.Tenant = tenant
	refreshed.Scope = scope

	// A failure to persist the refreshed token should not break the command;
	// the next invocation will simply refresh again.
	_ = auth.SaveToken(path, refreshed)

	return refreshed.AccessToken, nil
}

func (o *options) graphClient(ctx context.Context) (*graph.Client, error) {
	token, err := o.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	client := graph.NewClient(o.graphURL, token)
	client.HTTP = http.DefaultClient
	if o.verbose {
		client.Logf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "odcli: "+format+"\n", args...)
		}
	}
	return client, nil
}

func (o *options) clientIDValue() string {
	if o.clientID != "" {
		return o.clientID
	}
	return os.Getenv("ONEDRIVE_CLIENT_ID")
}

func tokenExpiry(token *auth.Token) string {
	if token.ExpiresAt.IsZero() {
		return "unknown expiry"
	}
	return token.ExpiresAt.Format(time.RFC3339)
}

func friendlyError(err error) error {
	var apiErr *graph.APIError
	if !errors.As(err, &apiErr) {
		return err
	}

	switch apiErr.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w (the access token is missing, expired, or lacks the required scope)", err)
	case http.StatusForbidden:
		return fmt.Errorf("%w (the signed-in account may not have permission to this sharing link)", err)
	case http.StatusNotFound:
		return fmt.Errorf("%w (the sharing link may have expired, or the signed-in account may not have access to it)", err)
	default:
		return err
	}
}

func formatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	const unit = 1024
	div, exp := int64(unit), 0
	for value := n / unit; value >= unit; value /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
