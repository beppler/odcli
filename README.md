# odcli

A small CLI for downloading and uploading files through OneDrive sharing
links. Commands are defined with [Cobra](https://github.com/spf13/cobra), so no
hand-written argument parsing is involved.

```text
$ odcli --help
Download and upload files through OneDrive sharing links

Usage:
  odcli [command]

Available Commands:
  download    Download a file from a OneDrive sharing link
  login       Sign in to Microsoft Graph with the device code flow
  logout      Remove cached credentials
  upload      Upload or replace a file through a OneDrive sharing link
```

## Requirements

- Go 1.27 or newer to build.
- A Microsoft Graph access token with the delegated `Files.ReadWrite`
  permission (your own files only). To use links to files other people shared
  with you, sign in with `--scope "Files.ReadWrite.All offline_access"`.
  Both OneDrive personal and OneDrive for Business / SharePoint sharing links
  are supported.

> Microsoft Graph requires authentication even when a sharing link itself opens
> anonymously in a browser. For uploads, the link must also allow editing.

## Build

```sh
go build -o odcli .
```

The module path in `go.mod` (`github.com/example/odcli`) is a placeholder;
change it if you publish the project.

## Authentication

### Option A: device-code sign-in (recommended)

You register your own application in Microsoft Entra ID once, then sign in from
the terminal with a short code. No client secret is needed.

1. **Register the application.** In the
   [Microsoft Entra admin center](https://entra.microsoft.com/) (or the Azure
   portal), go to **Identity → Applications → App registrations → New
   registration**.
   - **Name**: anything, for example `odcli`.
   - **Supported account types**:
     - *Any Entra ID Tenant + Personal Microsoft Accounts*: works for both
       OneDrive personal and OneDrive for Business / SharePoint links. odcli
       signs in personal accounts by default; work or school accounts pass
       `--tenant` (step 5).
     - *Accounts in this organizational directory only*: single-tenant, work
       or school accounts only. Sign in with `--tenant <directory-tenant-id>`
       (step 5).

     The portal may warn that "end users cannot grant consent to newly
     registered multitenant apps without verified publishers". That applies to
     work or school users in other organisations, not to personal accounts or
     users in your own tenant.
   - **Redirect URI**: choose **Public client/native (mobile & desktop)** and
     enter `https://login.microsoftonline.com/common/oauth2/nativeclient`.
     The device code flow never redirects to this address, but Microsoft
     rejects sign-in (`AADSTS500113`) if the app has no redirect URI at all,
     especially for personal Microsoft accounts. To add it after registering,
     open **Authentication → Add a platform → Mobile and desktop
     applications** and tick the `.../oauth2/nativeclient` URI.

   Click **Register**.
2. **Copy the IDs.** On the app's **Overview** page, copy the
   **Application (client) ID**. For a single-tenant app, also copy the
   **Directory (tenant) ID**.
3. **Allow public client flows.** Open **Authentication** (shown as
   **Authentication (Preview)** in the newer portal), go to **Settings** (called
   **Advanced settings** in the older layout), turn on **Allow public client
   flows**, and click **Save**.
4. **Add the Graph permission.** Open **API permissions → Add a permission →
   Microsoft Graph → Delegated permissions**, select **Files.ReadWrite**,
   and click **Add permissions**. Remove the default **User.Read** permission;
   odcli does not need it. odcli also requests `offline_access`
   automatically so it can refresh the token. If your tenant does not let users
   consent to apps, an administrator must click **Grant admin consent for
   &lt;tenant&gt;**.
5. **Sign in and cache the token:**

   ```sh
   # Personal Microsoft account (the default tenant is "consumers"):
   odcli login --client-id <application-client-id>

   # Work or school account, multi-tenant app registration:
   odcli login --client-id <application-client-id> --tenant organizations

   # Work or school account, single-tenant app registration:
   odcli login --client-id <application-client-id> --tenant <directory-tenant-id>

   # Or supply the client ID through the environment:
   export ONEDRIVE_CLIENT_ID=<application-client-id>
   odcli login
   ```

   The command prints a URL and a short code. Open the URL in any browser,
   enter the code, sign in with the account that can access the shared links,
   and approve the requested permission. The command finishes once sign-in
   completes.
6. **Token caching.** The token is stored in your user config directory with
   mode `0600`:
   - Linux: `~/.config/odcli/token.json`
   - macOS: `~/Library/Application Support/odcli/token.json`
   - Windows: `%AppData%\odcli\token.json`

   It is refreshed automatically. The tenant and scopes used at sign-in are
   stored with the token and reused when refreshing, so other commands never
   need `--tenant`.
7. **Check it works** by downloading a file from a link you can open:

   ```sh
   odcli download '<share-url>' -o -
   ```
8. **Sign out or switch accounts** with `odcli logout`, then run `odcli login`
   again.

Common sign-in errors:

- `AADSTS7000218` (client secret required): **Allow public client flows** is
  not enabled (step 3).
- `AADSTS500113` (no reply address registered) or a message that
  `redirect_uri` is required: add the redirect URI from step 1.
- `AADSTS50194` or `AADSTS50020`: the account type chosen in step 1 does not
  match the account or tenant you sign in with. Work or school accounts need
  `--tenant organizations` or `--tenant <directory-tenant-id>`; or change
  **Supported account types**.
- `odcli login` never finishes with a personal account: Microsoft is still
  waiting for sign-in to complete. Personal accounts are asked to sign in a
  second time to finish the flow; complete that step. If it still waits, sign
  in with the default `--tenant consumers` instead of `common`.
- `AADSTS65001` (consent required): the permission has not been consented to;
  ask an administrator to grant admin consent (step 4).

### Option B: use an existing access token

```sh
export ONEDRIVE_TOKEN='eyJ0eXAiOiJKV1Qi...'
# or
odcli download --token 'eyJ0eXAiOiJKV1Qi...' '<share-url>'
```

A quick way to get a short-lived token is the
[Graph Explorer](https://developer.microsoft.com/graph/graph-explorer): sign in,
open the **Access token** tab, and copy the token.

## Usage

### Download a file

```sh
# Save with the file name stored in OneDrive.
odcli download 'https://1drv.ms/u/s!AbCdEf...'

# Choose the local path.
odcli download 'https://1drv.ms/u/s!AbCdEf...' -o ./downloads/report.pdf

# Stream to stdout.
odcli download 'https://1drv.ms/u/s!AbCdEf...' -o -
```

The link must point to a single file. Downloads are streamed and written through
a temporary file, so an interrupted download does not leave a partial
destination file.

### Upload or replace a file

```sh
# Upload into the shared folder, keeping the local file name.
odcli upload 'https://1drv.ms/f/s!AbCdEf...' ./report.pdf

# Rename the file in OneDrive.
odcli upload 'https://1drv.ms/f/s!AbCdEf...' ./report.pdf --name final.pdf

# Keep both files if the name already exists.
odcli upload 'https://1drv.ms/f/s!AbCdEf...' ./report.pdf --if-exists rename

# Replace the contents of a shared file (the link points to the file).
odcli upload 'https://1drv.ms/u/s!AbCdEf...' ./updated-report.pdf
```

`--if-exists` accepts `replace` (the default), `rename`, or `fail` and applies
when the link points to a folder. Files up to 4 MiB are uploaded with a single
`PUT`; larger files use a resumable upload session with 10 MiB chunks.

If the sharing link points to a file rather than a folder, the file's contents
are replaced and `--name` cannot be used. This requires write access to that
file, which an "allow editing" sharing link provides.

## How it works

- A sharing URL is converted to a Graph sharing token: `u!` followed by the
  unpadded base64url encoding of the URL.
- `GET /shares/{token}/driveItem` resolves the shared item and its drive.
- Downloads use the item's pre-authenticated `@microsoft.graph.downloadUrl`
  when available, falling back to `/shares/{token}/driveItem/content`.
- Uploads to a folder target
  `/drives/{driveId}/items/{folderId}:/{name}:/content` (or
  `/createUploadSession` for large files). Replacing a shared file uses
  `/drives/{driveId}/items/{itemId}/content`. Both work for items shared from
  another drive or tenant, provided the signed-in account can write to them.

## Limitations

- A folder sharing link cannot be downloaded as a file; download a specific
  file link instead.
- Anonymous sharing links still require a Graph token for API access. Use
  `odcli login` or supply a token.
- Uploading to a folder in another tenant may require the signed-in account to
  have a guest account in that tenant and the appropriate permissions.
- No progress bar or automatic retry is implemented; interrupted uploads must be
  started again.

## Development

```sh
go test ./...
go vet ./...
```

Tests use `httptest` fake Graph servers and do not require Microsoft
credentials.

## License

Released under the [MIT License](LICENSE).
