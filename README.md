# Domwisp

A lightweight browser for AI agents, written in pure Go. Read pages, run
JavaScript with [Goja](https://github.com/dop251/goja), and fill forms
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

**With [Go 1.26+](https://go.dev/doc/install)**

```sh
go install github.com/crzptn/domwisp/cmd/domwisp@latest
```

**Build from source** with Go 1.26+ and Make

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

Send one JSON command per line. Each action returns page text and controls.
Use the `ref` from the latest snapshot.

| Command | Action |
| --- | --- |
| `{"op":"open","url":"/"}` | Load a page |
| `{"op":"snapshot"}` | Read the current page |
| `{"op":"fill","ref":2,"value":"hello"}` | Fill a field |
| `{"op":"click","ref":3}` | Click a link or button |
| `{"op":"wait","ms":250}` | Advance JavaScript timers |

Use `--allow-external` to follow public HTTPS links and `--allow-post` to
allow POST requests on the starting origin, including requests from scripts.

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

[Go API reference](https://pkg.go.dev/github.com/crzptn/domwisp)

[MIT licence](LICENCE)
