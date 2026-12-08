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
- A Microsoft Graph access token with the delegated `Files.ReadWrite.All`
  permission. Both OneDrive personal and OneDrive for Business / SharePoint
  sharing links are supported.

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

1. Register an application in the
   [Microsoft Entra admin center](https://entra.microsoft.com/) (or the Azure
   portal) as a **public client / native app**.
2. Under **Authentication**, enable **Allow public client flows**.
3. Under **API permissions**, add the Microsoft Graph delegated permission
   **Files.ReadWrite.All** and grant admin consent if your tenant requires it.
4. Sign in and cache the token:

```sh
odcli login --client-id <application-client-id>
```

The command prints a URL and a short code. Open the URL, enter the code, and
approve the requested permission. The token is cached under your user config
directory (for example `~/.config/odcli/token.json`) with mode `0600` and is
refreshed automatically.

`--client-id` can also be supplied through `ONEDRIVE_CLIENT_ID`. Single-tenant
app registrations should pass `--tenant <tenant-id>` to `login`; the tenant is
stored with the cached token and reused when refreshing.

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
