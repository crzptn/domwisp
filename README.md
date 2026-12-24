# Domwisp

A single-tab, non-visual browser for Go programs and background workers. Each session belongs to one user and starts at one approved origin. It reads HTTP responses, executes classic page scripts and returns a compact snapshot of text and controls. The caller supplies the agent or other automation logic.

The Go binary embeds a small JavaScript compatibility layer. It uses [Goja](https://github.com/dop251/goja), Go's HTTP stack, `x/net/html` and Cascadia. There is no browser installation, display server, Node.js process or C dependency.

## Try it

Use Go 1.26 or later.

```sh
make build
./build/domwisp --help
./build/domwisp version
./build/domwisp open https://example.com/
```

Run `make format` (or `make fmt`) to format the project's Go files with `gofmt`. Run `make clean` to remove the built `./build/domwisp` executable.

`open` prints one snapshot and exits. It uses the URL's origin unless you supply `--origin`. For a persistent tab, start the worker and keep stdin open.

```sh
./build/domwisp worker --origin https://example.com --allow-external
```

Send one JSON object per line and read one JSON result from stdout before sending another. EOF exits. There is no listening socket. Omitting the subcommand still starts the worker, and the binary accepts the original single-dash flags.

| Command | Effect |
| --- | --- |
| `{"op":"open","url":"/inbox"}` | Load a path or approved URL. |
| `{"op":"snapshot"}` | Read the current document without reloading. |
| `{"op":"fill","ref":4,"value":"Tomorrow"}` | Set an editable field and dispatch input and change events. |
| `{"op":"click","ref":5}` | Activate a link, button or field. |
| `{"op":"wait","ms":250}` | Advance virtual timers. The worker is idle between commands. |

Every successful action returns a snapshot. For example, a local messaging page might return

```json
{
  "url": "https://app.example/inbox",
  "status": 200,
  "title": "Inbox",
  "text": "When are you free? Send",
  "controls": [
    {"ref": 4, "kind": "textarea", "label": "Reply"},
    {"ref": 5, "kind": "button", "label": "Send"}
  ]
}
```

Use references from the latest result. Navigation invalidates previous references. Controls are capped at 200 and body text at about 16 KB. Hidden fields and editable values are omitted. URL queries and fragments are stripped from the snapshot. A page can still display private data, including a value copied by a script.

Errors return `{"error":"..."}`. HTTP error responses can produce a snapshot with a non-2xx status. Check status, optional script warnings and the actual page outcome before assuming an action succeeded. A timed-out write may already have reached the server.

## Test login on localhost

Run `python3 test-data/server.py` in one terminal. It uses only the Python standard library. Both the username and password are `admin`.

| Path | What it tests |
| --- | --- |
| [`/login-with-cookies`](http://localhost:9090/login-with-cookies) | A path-scoped HttpOnly session cookie sent on the next request. |
| [`/login-with-to-local-storage`](http://localhost:9090/login-with-to-local-storage) | JavaScript stores a token in localStorage and sends it as a bearer token on reload. |

In another terminal, create a temporary test key once and start a worker.

```sh
export DOMWISP_KEY="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
./build/domwisp worker --origin http://localhost:9090 --allow-post --profile test-data/login.profile
```

For a fresh profile and worker, send these commands one at a time. Use the control references in your own snapshot if they differ.

```jsonl
{"op":"open","url":"/login-with-cookies"}
{"op":"fill","ref":2,"value":"admin"}
{"op":"fill","ref":3,"value":"admin"}
{"op":"click","ref":4}
{"op":"open","url":"/login-with-to-local-storage"}
```

The second route should still show a login form. Sign in there using its own references. Press Ctrl+D, rerun just the worker command with the same key and profile, and open both paths again. Both should show **Logged in as admin**. Log out of either page to check that the other one stays signed in. Keep the Python server running throughout the test because it generates new tokens on startup. Use only test credentials.

## Visit external links

Restart the worker with the opt-in flag, or set `AllowExternal: true` in Go.

```sh
./build/domwisp worker --origin https://example.com --allow-external
```

Send `{"op":"open","url":"/"}`, find the “Learn more” reference in the result and send `{"op":"click","ref":10}` using that reference. You can also open an external URL directly with `{"op":"open","url":"https://www.iana.org/help/example-domains"}`.

The flag allows explicit opens, anchor clicks and their GET redirects to public HTTPS destinations on port 443. The worker checks resolved addresses before connecting. Each external origin gets separate in-memory cookies and storage, up to 32 external origins per worker. External sites cannot redirect back into the primary login session. Open the primary URL directly to return.

Only the starting origin can use your encrypted profile or `--allow-post`. To log in and save state on another site, start a worker with that site as its origin and a separate profile.

## Use from another Go project

| Import | Purpose |
| --- | --- |
| [`github.com/crzptn/domwisp`](domwisp.go) | Create a session with `domwisp.New` and use `Open`, `Find` on snapshots, `Fill`, `Click`, `Wait` and `Snapshot`. |
| [`github.com/crzptn/domwisp/core`](core/session.go) | Browser implementation and types shared with the root package. |
| [`github.com/crzptn/domwisp/worker`](worker/worker.go) | Run the JSON Lines protocol over any `io.Reader` and `io.Writer`. |
| [`github.com/crzptn/domwisp/cmd`](cmd/root.go) | Embed the command tree in another Cobra application. |

Only the CLI imports Cobra. [`cmd/domwisp`](cmd/domwisp/main.go) is the standalone executable.

Once published, install the library with `go get github.com/crzptn/domwisp` or the CLI with `go install github.com/crzptn/domwisp/cmd/domwisp@latest`.

To develop against a local checkout, adjust the path below and run `go mod tidy` in the consuming project after adding the import.

```sh
go mod edit -require=github.com/crzptn/domwisp@v0.0.0 -replace=github.com/crzptn/domwisp=../domwisp
```

The following function targets the same page structure as the local messaging test. The caller supplies the approved message and a session it owns.

```go
package inbox

import (
    "context"

    "github.com/crzptn/domwisp"
)

func Reply(ctx context.Context, s *domwisp.Session, message string) (domwisp.Snapshot, error) {
    page, err := s.Open(ctx, "/inbox")
    if err != nil { return page, err }
    field, err := page.Find("textarea", "Reply")
    if err != nil { return page, err }
    page, err = s.Fill(ctx, field, message)
    if err != nil { return page, err }
    send, err := page.Find("button", "Send")
    if err != nil { return page, err }
    return s.Click(ctx, send)
}
```

Create a session once and call its methods serially. `Find` requires a unique exact match. For a generic agent loop use `session.Do(ctx, action)`. See [TestMessaging](browser_test.go) for a local test that resumes a login and sends one authenticated reply.

```go
s, err := domwisp.New(domwisp.Config{
    Origin: "https://app.example",
    AllowPost: true,
    Profile: profilePath,
    Key: keyFromSecretStore,
})
if err != nil { return err }
defer s.Close()
```

To serve JSON actions from your own process, import `github.com/crzptn/domwisp/worker` and call `worker.Serve(ctx, s, input, output)`. The caller owns the session and streams. You can wrap the session's `Do` method to check permissions before dispatching actions.

To add the CLI to an existing Cobra application, import `github.com/crzptn/domwisp/cmd` and call `root.AddCommand(cmd.NewRootCommand())`. Each call creates a fresh command tree with its own flag values. The parent controls input, output and execution context.

## Login and storage

1. The trusted host chooses the origin and a separate profile and key per user. Omit Profile and Key for an in-memory session.
2. Open the login page. Have the host supply credentials directly to `Fill` outside the model conversation, then click the submit button. Hidden form values travel with the form. Verify the resulting account page.
3. Reopen the same profile to resume. The worker saves cookies (including session cookies) and localStorage after changes. sessionStorage survives navigation in the current tab and is discarded on close. HttpOnly cookies are unavailable to page scripts. Each Web Storage area allows 5 MiB and 4096 keys.
4. To revoke access, sign out on the site, close the worker and remove the saved profile. Deleting a file alone does not revoke server sessions.

For the CLI, set `DOMWISP_KEY` to 64 hex digits representing 32 random bytes from a secret store, then supply `--profile /private/path/user.profile`. Existing profiles still work with the same key and origin. The CLI falls back to `AGENT_WEB_KEY` when `DOMWISP_KEY` is unset. The profile uses AES-256-GCM bound to the configured origin. Keep the key separate and the directory private. Only one live worker should own a profile. Never send the key, credentials, cookies or raw command logs to a model.

## Scope and limits

- A trusted host selects the HTTPS origin. Plain HTTP is available only on `localhost` or literal loopback IPs for development. External navigation is off by default. Forms, scripts and fetch remain tied to the current page's origin even with external browsing enabled. CDN scripts and cross-site identity providers will not work.
- GET is enabled by default. `--allow-post` or `AllowPost: true` permits **all** same-origin POSTs, including scripts during page load. This is a session-wide permission. GETs can also cause changes. Gate sensitive operations in the host and treat page content as untrusted data.
- The DOM is an approximation. There is no layout, screenshot, full CSS visibility calculation, browser-grade isolation or CSP enforcement. Classic scripts run after parsing. Fetch uses blocking HTTP with a Promise interface, GET or POST, string bodies, and a small header allowlist. Timers run on `wait`. Each action has a 30-second deadline, up to 24 loads plus limited redirects, and a 2 MiB response limit per load.
- No ES modules, IndexedDB, service workers, WebSockets, WebAuthn or general support for complex single-page apps. The messaging example is a fixture. Live X/Twitter posting and scheduling are outside this prototype.
- Use controlled sites and test accounts. Goja interruption cannot stop every native operation or constrain memory. For untrusted sites, isolate the worker in its own process with external CPU, memory, filesystem and network limits. Never let a model choose the approved origin, profile path or authorization flags.

## Releases

`domwisp version` prints the version, full Git commit and UTC release build time. Local `make build` binaries report `dev` and use `unknown` for the commit and date. Use `domwisp --version` for the short form.

The [release workflow](.github/workflows/release.yml) runs on tag pushes to `crzptn/domwisp`. Use semantic version tags such as `v0.1.0`. Branch pushes, tag deletions and other repositories do not publish releases.

After the Go tests pass, [GoReleaser](.goreleaser.yaml) publishes Linux, macOS and Windows archives for amd64 and arm64, along with SHA-256 checksums. To build a local preview without publishing, run `goreleaser release --snapshot --clean` from a Git checkout. Preview files go to `build/dist/`, separate from `build/domwisp`.
