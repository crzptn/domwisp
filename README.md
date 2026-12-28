# Domwisp

A lightweight browser for AI agents, written in pure Go. Read pages, run
JavaScript with [Sobek](https://github.com/grafana/sobek), and fill forms
without Chromium.

## Install

**Linux and macOS**

```sh
curl -fsSL https://raw.githubusercontent.com/crzptn/domwisp/master/install.sh | sh
```

Installs the latest release to `~/.domwisp/bin/domwisp` and adds it to your
shell's PATH. Restart your terminal afterward.

[Prebuilt binaries](https://github.com/crzptn/domwisp/releases) are available
for Linux, macOS, and Windows on amd64 and arm64.

**With [Go 1.27.0+](https://go.dev/doc/install)**

```sh
go install github.com/crzptn/domwisp/cmd/domwisp@latest
```

**Build from source** with Go 1.27.0+ and Make

```sh
git clone https://github.com/crzptn/domwisp.git
cd domwisp
make build
./build/domwisp --help
```

## Usage

Print a page snapshot and exit.

```sh
domwisp open https://example.com/
```

Keep a session open for multiple actions.

```sh
domwisp worker --origin https://example.com
```

Send one JSON command per line. Use the `ref` from a control, landmark or
query match, or target an element with a CSS `selector`.
See the [worker guide](docs/doc.md) for command fields and a local playground.
For [browser defaults](docs/doc.md#configuration), edit `~/.domwisp/config.json`
or pass `--config` with a file like [config.example.json](config.example.json).

| Command | Action |
| --- | --- |
| `{"op":"open","url":"/"}` | Load a page |
| `{"op":"back"}` | Go to the previous page |
| `{"op":"forward"}` | Go to the next page after going back |
| `{"op":"reload"}` | Refresh the current page |
| `{"op":"scroll","selector":"#items","direction":"bottom","steps":5}` | [Scroll a feed five times](docs/doc.md#scrolling) |
| `{"op":"snapshot"}` | Read the current page |
| `{"op":"snapshot","selectors":true}` | Include generated CSS selectors |
| `{"op":"snapshot","selector":"article","offset":0,"limit":4000}` | [Read part of a long page](docs/doc.md#reading-long-pages) |
| `{"op":"query","selector":"input"}` | Find visible inputs and their refs |
| `{"op":"query","ref":7,"selector":"a"}` | Find links inside element 7 |
| `{"op":"html","selector":"form"}` | Inspect filtered HTML |
| `{"op":"fill","ref":2,"value":"hello"}` | Fill a field or contenteditable region |
| `{"op":"click","selector":"button.save"}` | Click an element |
| `{"op":"press","key":"Control+Enter"}` | Send a key or shortcut to the focused element |
| `{"op":"select","selector":"#country","value":"US"}` | Choose a dropdown option by value |
| `{"op":"upload","ref":12,"path":"photos/pic.jpg"}` | [Attach a file](docs/doc.md#file-uploads) from an approved directory |
| `{"op":"wait","ms":250}` | Advance JavaScript timers |
| `{"op":"waitFor","selector":"#inbox","timeout":5000}` | Advance timers until an element matches |

Timers are [virtual by default](docs/doc.md#waiting). Use `--timers real` to run
them between commands. Add `"background":true` to an action to return while
[fetch and XHR requests](docs/doc.md#background-requests) run in parallel.

History keeps up to 100 entries. Back and forward preserve the live page for
same-document entries and fetch other pages again. Domwisp skips POST replays.
Pages support [ES modules](docs/doc.md#es-modules), [approved CDN scripts](docs/doc.md#cdn-scripts),
[streaming fetch](docs/doc.md#streaming-fetch), [WebSockets](docs/doc.md#websockets),
[EventSource](docs/doc.md#eventsource) and
[XMLHttpRequest and FormData](docs/doc.md#requests-and-forms).

Use `--allow-external` to follow public HTTPS links. Use `--request-origin`
for [cross-origin APIs](docs/doc.md#cross-origin-requests). POST requires
`--allow-post` on both the starting site and approved API origins.

To keep cookies and localStorage between runs, use `--profile session.profile`
and set `DOMWISP_KEY` to the same secret key each time (64 random hex digits).

## Go library

```sh
go get github.com/crzptn/domwisp
```

Open a page and print its title and text.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/crzptn/domwisp"
)

func main() {
	session, err := domwisp.New(domwisp.Config{Origin: "https://example.com"})
	if err != nil {
		log.Fatal(err)
	}
	defer session.Close()

	page, err := session.Open(context.Background(), "/")
	if err != nil {
		log.Print(err)
		return
	}
	fmt.Println(page.Title)
	fmt.Println(page.Text)
}
```

Use `session.Back(ctx)`, `session.Forward(ctx)`, or `session.Reload(ctx)`
to navigate in the same session. [Go API reference](https://pkg.go.dev/github.com/crzptn/domwisp)

[MIT licence](LICENCE)
