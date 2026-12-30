# Domwisp worker

The playground uses [domwisp.test.local](https://domwisp.test.local/) over HTTPS.
Make sure `/etc/hosts` maps `domwisp.test.local` to `127.0.0.1` and your system
trusts Caddy's local CA.

From the repository root, start the Python server and Caddy in separate terminals.

```sh
python3 test-data/server.py
```

```sh
caddy run --config Caddyfile.local --adapter caddyfile
```

In another terminal, build and start the worker with `config.example.json`.

```sh
make run
```

Send one JSON object per line. Start with `open`. Most commands return a
snapshot with `url`, `status`, `title`, `text` and `controls`. Failed commands
return an `error`.
The worker keeps the same session until you close its input with Ctrl+D.

Inspect the browser settings, then build and follow a link to check URL encoding.

```jsonl
{"op":"open","url":"/"}
{"op":"snapshot","selector":"#browser"}
{"op":"fill","selector":"#query","value":"Go + JavaScript"}
{"op":"click","selector":"#build-url"}
{"op":"click","selector":"#generated-link"}
{"op":"snapshot","selector":"#decoded"}
```

The final snapshot shows `Search term “Go + JavaScript” · Tags go, browser`.

## Configuration

The CLI reads `~/.domwisp/config.json` if it exists. Use `--config PATH` for
another file. Start with [config.example.json](../config.example.json) or
set just the fields you need.

```json
{
  "browser": {"userAgent": "Reader/1.0", "language": "fr-CA"},
  "javascript": {"timers": "virtual", "maxConcurrentRequests": 6},
  "viewport": {"width": 390, "height": 844},
  "snapshot": {"limit": 1000, "controlsLimit": 20, "landmarksLimit": 5}
}
```

Each field uses the first available value in this order.

1. The current action's response options
2. CLI flags
3. Environment variables
4. The JSON file
5. Built-in defaults

| CLI flag | Environment variable | JSON field |
| --- | --- | --- |
| `--config` | `DOMWISP_CONFIG` | — |
| `--user-agent` | `DOMWISP_USER_AGENT` | `browser.userAgent` |
| `--platform` | `DOMWISP_PLATFORM` | `browser.platform` |
| `--language` | `DOMWISP_LANGUAGE` | `browser.language` |
| `--script-origin` | `DOMWISP_SCRIPT_ORIGIN` | `javascript.scriptOrigins` |
| `--request-origin` | `DOMWISP_REQUEST_ORIGIN` | `javascript.requestOrigins` |
| `--timers` | `DOMWISP_TIMERS` | `javascript.timers` |
| `--max-concurrent-requests` | `DOMWISP_MAX_CONCURRENT_REQUESTS` | `javascript.maxConcurrentRequests` |
| `--allow-post` | `DOMWISP_ALLOW_POST` | `navigation.allowPost` |
| `--allow-external` | `DOMWISP_ALLOW_EXTERNAL` | `navigation.allowExternal` |
| `--upload-dir` | `DOMWISP_UPLOAD_DIR` | `uploads.directories` |
| `--allow-external-uploads` | `DOMWISP_ALLOW_EXTERNAL_UPLOADS` | `uploads.allowExternal` |
| `--upload-max-size` | `DOMWISP_UPLOAD_MAX_SIZE` | `uploads.maxSize` |
| `--selectors` | `DOMWISP_SELECTORS` | `snapshot.selectors` |
| `--snapshot-limit` | `DOMWISP_SNAPSHOT_LIMIT` | `snapshot.limit` |

Use `--allow-post=false` to override a saved permission. Keep profile keys in
`DOMWISP_KEY`. An explicit file must exist. Invalid JSON and unknown fields
stop startup.

In Go, `domwisp.New` uses the supplied settings. To load a file, call
`cfg, err := domwisp.LoadConfig(path)`, check the error, set `cfg.Origin`,
then call `domwisp.New(cfg)`.

## Page scripts

HTTP requests and `navigator` share the user agent and language preferences.
`browser.language` comes first in `navigator.languages` and `Accept-Language`.
Pages see `navigator.onLine` as true. Individual network requests can still fail.
The platform defaults to the host OS. Setting `browser.cookiesEnabled` to
`false` disables HTTP cookies and `document.cookie` while preserving saved
cookies and localStorage.

The default screen is 1920×1080 and the viewport is 1280×720 CSS pixels.
An omitted viewport dimension inherits the corresponding explicit screen
dimension. Scripts can read `screen`, `innerWidth`, `innerHeight` and
`devicePixelRatio`. Basic `matchMedia` queries support viewport width, height,
orientation and resolution. Dimensions stay fixed and Domwisp skips CSS layout.

### Locale and time zone

`Intl.Collator`, `Intl.NumberFormat` and `Intl.DateTimeFormat` use the
configured language unless a script supplies a locale. Dates default to UTC
and support named time zones and daylight saving changes. Gregorian date,
list and relative time formatting cover common patterns in English, French,
German, Italian, Japanese, Portuguese, Spanish and Chinese. Some locale
variants and abbreviated styles use the base language or long forms.

Try the same instant in Tokyo and New York on the playground.

```jsonl
{"op":"select","selector":"#intl-locale","value":"de-DE"}
{"op":"select","selector":"#intl-zone","value":"Asia/Tokyo"}
{"op":"snapshot","selector":"#intl-result"}
{"op":"select","selector":"#intl-zone","value":"America/New_York"}
{"op":"snapshot","selector":"#intl-result"}
```

### Browser API checks

The playground uses a message channel and performance marks to time a DOM
update. Run these commands after opening `/`. Look for `Template Ready to chat`
and `Selected Ready` in the result.

```jsonl
{"op":"click","selector":"#run-checks"}
{"op":"snapshot","selector":"#check-result"}
```

`MutationObserver` reports changes made through DOM methods and editor fills.
`ResizeObserver` uses explicit pixel dimensions. `IntersectionObserver` checks
whether a connected element is hidden or outside its root. It cannot tell
how much of an element is on screen. Shadow roots are accessible to page
scripts through `shadowRoot` in open mode. Snapshots traverse the light DOM.
Scripts can parse markup in a detached document with `createRange()`, walk
the nodes with `TreeWalker` or `NodeIterator`, and serialize them with
`XMLSerializer`. Use `template.content.cloneNode(true)` to insert a copy into
the page. Detached documents and template contents do not load scripts.

`DOMParser.parseFromString()` accepts HTML, XML, XHTML and SVG. Malformed
XML returns a document containing `parsererror`. Input is limited to 2 MiB.
XML nesting is limited to 512 levels.

### Components and animations

Use `customElements.define()` to register autonomous elements such as
`<dw-state>`. Existing elements upgrade in place. Domwisp calls connection,
disconnection, adoption and observed attribute callbacks. Customized built-in
elements using `extends` are unsupported.

`Element.animate()` uses the page clock. Scripts can pause, resume, reverse,
finish or cancel an animation and await its `finished` promise. Frame
callbacks share a timestamp. Domwisp simulates timing without painting or
interpolating CSS properties.

The playground component parses HTML and XML, handles a microtask exception
and a rejected promise, and runs a 120 ms animation. Look for `Shared frame`
and `Animation finished`.

```jsonl
{"op":"click","selector":"#run-runtime"}
{"op":"wait","ms":150}
{"op":"snapshot","selector":"#runtime-result"}
```

### IndexedDB

Pages can use `indexedDB.open()` to create and upgrade databases. Supported
operations include read and write transactions, object stores, indexes, key
ranges, cursors and structured values. A failed transaction rolls back its
writes. Transactions run serially per database. Cursors read the matching
records present when opened.

Each origin has a separate 5 MiB quota for serialized IndexedDB data.
The primary origin's databases persist across runs with an encrypted
profile. Without a profile, data lasts until the session closes.

Save a draft on the playground and read it after a reload.

```jsonl
{"op":"click","selector":"#db-add"}
{"op":"reload"}
{"op":"click","selector":"#db-read"}
{"op":"snapshot","selector":"#db-result"}
{"op":"click","selector":"#db-clear"}
```

`URL` and `URLSearchParams` are available automatically. A URL's `searchParams`
stays in sync with its query string. Existing origin and POST rules apply to
`fetch`, `XMLHttpRequest` and navigation.

### CDN scripts

Classic scripts and ES modules from the page's origin work by default. To let the primary
site load scripts from a CDN, repeat `--script-origin https://cdn.jsdelivr.net`
for each trusted origin, or set the list in your config.

```json
{
  "javascript": {
    "scriptOrigins": ["https://cdn.jsdelivr.net"]
  }
}
```

In Go, set `cfg.JavaScript.ScriptOrigins` before calling `domwisp.New`.
Each entry must be a public HTTPS origin on port 443. Domwisp checks redirects
against the list and omits session cookies on CDN requests. The downloaded
code runs with the page's privileges. Only approve origins you trust.
This permission is independent of `--allow-external`, fetch and XHR.

Domwisp runs classic `<script src>` tags and scripts added with `appendChild`.
It checks `integrity` hashes using SHA-256, SHA-384 or SHA-512 when provided.

External scripts download concurrently within the configured request limit.
Classic scripts execute in document order within their loading phase.
Sibling module imports download concurrently and evaluate in dependency order.
Scripts, imports and dynamically inserted stylesheet links share the same
origin policy and download budget per action. Stylesheet links fire `load`
or `error` so page scripts can continue after loading CSS.
`javascript.maxScriptRequests` defaults to 128 and `javascript.maxScriptBytes`
defaults to 33554432 (32 MiB total after decompression). Each download counts
once. The example config raises the request count to 512 for larger module
graphs. Fetch and XHR keep their separate 2 MiB response limit.
Actions `open`, `back`, `forward`, `reload`, `wait` and `waitFor` allow up to 90
seconds overall and 30 seconds per document or script download. An earlier
Go context deadline takes precedence.

Within one session, Domwisp reuses compiled classic scripts and transformed
module source when the origin, URL and downloaded bytes match. Each new page
gets fresh globals and module state. The cache holds up to 64 entries with an
8 MiB source budget. It skips responses over 4 MiB and those marked `no-store`.
Requests and integrity checks still run on each load.

The playground delays the first download. Both runs should show
`first → second` with an increasing run number.

```jsonl
{"op":"click","selector":"#run-scripts"}
{"op":"click","selector":"#run-scripts"}
{"op":"snapshot","selector":"#script-result"}
```

The playground loads a pinned Day.js script on demand. Use the example config
and an internet connection. The last command should show “Day.js · February 29, 2024”.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#load-cdn"}
{"op":"snapshot","selector":"#cdn-result"}
```

### DOM updates

Page scripts can change `data-*` attributes with `dataset` and CSS classes
with `classList`. Use `children` for elements or `childNodes` to include text
and comments. Both collections reflect changes as the page runs. Moving a
node with `insertBefore` or `appendChild` keeps its listeners and ref. Scripts
can also remove nodes with `removeChild` and insert a `DocumentFragment`.
`document.styleSheets` lists inline and linked stylesheet nodes. Domwisp
doesn't download CSS or compute styles and layout.

In the playground, each click replaces the text between two comment markers.

```jsonl
{"op":"click","selector":"#dom-update"}
{"op":"snapshot","selector":"#dom-result"}
{"op":"html","selector":"#dom-result"}
```

### Script warnings

Snapshots include up to 32 distinct warnings per page. When available,
warnings show the error type, missing method or variable, and the line and
column in the executed script. Line numbers can change after a transform.
Blocked CDN scripts may include the origin. Domwisp omits URL paths, query
strings, arbitrary exception messages and stack traces.

Exceptions in event listeners and `queueMicrotask()` trigger a window
`error` event. An uncaught promise rejection triggers `unhandledrejection`.
Attaching a handler later triggers `rejectionhandled`. A handler attached
during the same microtask checkpoint suppresses both events.

Click the playground's warning button to try a missing method.

```jsonl
{"op":"click","selector":"#diagnose"}
{"op":"snapshot","selector":"#warning-result"}
```

### ES modules

Domwisp runs inline and external `<script type="module">` tags. Modules
support named and default exports, re-exports, dynamic `import()`, top-level
`await` and `import.meta.url`. Each document shares one instance per module
URL. By default, module scripts run after regular scripts and before
`DOMContentLoaded`. Domwisp skips classic scripts marked `nomodule`.

Use relative paths such as `./counter.js`, root paths or full URLs. Relative
imports use the importing script's final URL after redirects. Inline modules
use the document base URL. Each dependency must have a JavaScript MIME type
and come from the page's origin or an [approved CDN](#cdn-scripts).
Static dependencies load during linking. Dynamic `import()` downloads share
the request queue with fetch and XHR and count toward `pendingRequests`.
Domwisp uses [esbuild](https://esbuild.github.io/) to transform async
generators (`async function*`) and class fields that reference `super` in
classic scripts and modules. Integrity checks use the original bytes. Code created with
`eval` or `new Function` bypasses the transform. Node APIs and some
destructured exports remain unsupported.

An inline import map can give modules short names. Put it before the scripts
that use it. The playground uses both an exact name and a directory prefix.

```html
<script type="importmap">
  {"imports": {"counter": "./modules/counter.js", "tools/": "./modules/"}}
</script>
```

Both `import` and `import()` use the map. Targets resolve against the document
base URL. A matching `scopes` entry takes precedence over global `imports`.
Unmapped bare names fail. Mapped URLs still need an approved script origin.

The playground reads a counter with a static import. Each click dynamically
imports a function that updates the same counter. The snapshots show 0 and 2.

```jsonl
{"op":"open","url":"/"}
{"op":"snapshot","selector":"#module-result"}
{"op":"click","selector":"#module-step"}
{"op":"click","selector":"#module-step"}
{"op":"snapshot","selector":"#module-result"}
```

On the same page, load a 2.5 MiB module that uses `super` in a class field.
The result should read “Loaded 2.5 MiB”.

```jsonl
{"op":"click","selector":"#module-large"}
{"op":"snapshot","selector":"#bundle-result"}
```

### WebSockets

Page scripts can use `new WebSocket('/socket')` to connect to the current
origin. HTTPS pages use `wss:` and local HTTP pages use `ws:`. The handshake
uses the page's cookie jar and user agent. Cross-origin connections and
handshake redirects are blocked. `--allow-post` only governs HTTP POST requests.

Sockets support subprotocols, text, binary messages, `Blob`, `ArrayBuffer`
and the `open`, `message`, `error` and `close` events. A document can have
eight sockets. Each socket accepts messages up to 2 MiB and queues up to
32 outgoing messages with a combined buffer limit of 2 MiB.

Messages arrive in real time in either timer mode. Open sockets stay out of
`pendingRequests`, so actions can finish while a connection stays open. Use
`waitFor` to wait for the page to display a reply. Loading a new document
or closing the session cancels its sockets.

```jsonl
{"op":"open","url":"/"}
{"op":"fill","selector":"#ws-message","value":"Hello"}
{"op":"click","selector":"#ws-send"}
{"op":"waitFor","selector":"#ws-closed","timeout":3000}
{"op":"snapshot","selector":"#ws-result"}
```

The local server echoes the message. The result should read “Echo · Hello · Closed 1000”.

### EventSource

Page scripts can use `new EventSource('/events')` to receive server-sent
events. Streams share the page's cookies and stay on its origin, including
redirects. Use `onmessage` for regular messages and `addEventListener` for
named events. Call `close()` to stop listening.

The playground's **Realtime data** view streams a scripted reply from the
local server. Try the prefilled prompt, or enter “Write a haiku” or “Tell a joke”.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#nav-realtime"}
{"op":"click","selector":"#stream-send"}
{"op":"waitFor","selector":"#stream-answer","timeout":3000}
{"op":"waitFor","selector":"#stream-done","timeout":10000}
{"op":"snapshot","selector":"#stream-answer"}
```

The first wait returns when a word arrives. The second waits for the
playground's `done` event. Inspect `#stream-log` for recent messages or click
`#stream-stop` during a reply to keep the partial text. Clicking `#nav-feed`
stops the reply and returns to your previous feed position.

Streams run in real time in both timer modes and stay out of `pendingRequests`.
Domwisp reconnects after interruptions using `Last-Event-ID` and the server's
`retry` delay (default 3 seconds, minimum 100 ms). A non-200 response,
including HTTP 204, or an invalid content type ends the stream. Each document
can open six streams with up to 2 MiB of data per event. Navigation to a new
document or closing the session cancels all streams.

### Streaming fetch

In **Realtime data**, select **Streaming fetch** to receive a simulated reply
as plain text. The first wait shows the start of the reply. The second waits
for the last chunk. Click `#stream-stop` at any point to keep a partial reply.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#nav-realtime"}
{"op":"select","selector":"#transport","value":"fetch"}
{"op":"fill","selector":"#stream-prompt","value":"Write a haiku"}
{"op":"click","selector":"#stream-send"}
{"op":"waitFor","selector":"#stream-answer","timeout":3000}
{"op":"waitFor","selector":"#stream-done","timeout":10000}
{"op":"snapshot","selector":"#stream-answer"}
```

`fetch()` resolves when the headers arrive. Page scripts can use
`response.body.getReader()` or iterate over the `ReadableStream`. Chunks are
`Uint8Array` values. A character can span several chunks.

```js
const output = document.querySelector('#stream-log')
const response = await fetch('/reply?topic=haiku')
const decoder = new TextDecoder()
for await (const chunk of response.body) {
  output.textContent += decoder.decode(chunk, {stream: true})
}
output.textContent += decoder.decode()
```

Live bodies continue between commands and stay out of `pendingRequests`.
Use `waitFor` to observe page updates. Actions still wait for full-body
reads with `text()`, `json()`, `bytes()`, `arrayBuffer()` or `blob()` unless
you set `"background":true`. Consume the body once or cancel it to free the
request slot. Fetch requests have a 30-second deadline and a 2 MiB body limit.

`TextEncoder`, `TextDecoder` and their stream variants support UTF-8.
On the **Feed** view, try a byte-by-byte round trip through a
`TransformStream` and a `WritableStream`.

```jsonl
{"op":"click","selector":"#nav-feed"}
{"op":"click","selector":"#codec-run"}
{"op":"snapshot","selector":"#codec-result"}
```

### Cross-origin requests

Fetch and XHR default to the page's origin. Repeat `--request-origin` to
allow specific public HTTPS APIs on port 443 from the starting page.
The permission is separate from navigation and script loading. POST still
requires `--allow-post`. Only approve sites you trust with page data.

Domwisp checks [CORS](https://fetch.spec.whatwg.org/#cors-protocol),
including preflight for JSON and custom headers. Cross-origin requests
can set `Accept`, POST `Content-Type` and most `X-*` headers. Domwisp
omits cookies and `Authorization`, blocks redirects and filters response
headers. Setting `credentials: "include"` or `xhr.withCredentials` requires
explicit server consent but does not enable a cross-origin cookie jar.

For the playground, run `DOMWISP_REQUEST_ORIGIN=https://cdn.jsdelivr.net make run`.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#load-package"}
{"op":"snapshot","selector":"#package-result"}
```

### Checking a live editor

This configuration loaded Gemini's signed-out editor during testing. The site
may change its hosts, labels or sign-in requirements. Review each origin before
granting access. This example leaves POST disabled.

```sh
./build/domwisp worker --origin https://gemini.google.com --config config.example.json \
  --script-origin https://gemini.gstatic.com --script-origin https://www.gstatic.com \
  --script-origin https://www.google.com \
  --request-origin https://geminiweb-pa.clients6.google.com \
  --request-origin https://www.gstatic.com --request-origin https://waa-pa.clients6.google.com
```

```jsonl
{"op":"open","url":"/app"}
{"op":"wait","ms":1000}
{"op":"query","selector":"[contenteditable=true][aria-label*=Gemini]"}
{"op":"fill","selector":"[contenteditable=true][aria-label*=Gemini]","value":"Draft","background":true}
{"op":"wait","ms":500,"background":true}
{"op":"fill","selector":"[contenteditable=true][aria-label*=Gemini]","value":"","background":true}
```

Use the editor's current `ref` if there are multiple matches. A snapshot omits
the draft text. Look for the Send button to check that the page handled the
edit. Sending requires `--allow-post` and enables other page-initiated POSTs
on the permitted origins.

After sending the first prompt in a new chat, wait for text and read just
the reply. With virtual timers, a fixed `wait` can finish while the server is
still responding.

```jsonl
{"op":"waitFor","selector":"#chat-history model-response message-content .markdown:not(:empty)","timeout":45000}
{"op":"snapshot","selector":"#chat-history model-response message-content"}
```

For a longer reply, wait for `#chat-history model-response message-actions`
and repeat the snapshot. For later turns, query `#chat-history message-content`
and use the latest match's `ref` to avoid reading the first reply again.

### Requests and forms

`XMLHttpRequest` supports same-origin GET and authorized POST, ready-state
and progress events, response headers, and text, JSON, ArrayBuffer and Blob
responses. Fetch and asynchronous XHR share six concurrent request slots by
default. Set `javascript.maxConcurrentRequests` to a value from 1 to 24.
The session runs JavaScript callbacks one at a time. Synchronous XHR
(`open(method, url, false)`) blocks the page until the response arrives.

Use `xhr.abort()` or pass an `AbortController` signal to `fetch` to cancel
queued or active requests. Loading a new document or closing the session
also cancels outstanding requests. Cancellation cannot undo a server write.

Same-origin request headers are limited to `Accept`, `Authorization`, `X-CSRF-Token`,
`X-Requested-With` and POST `Content-Type`. Cookie headers stay under
browser control.

`new FormData(form)` collects successful fields in order, including repeated
names. Send it with XHR or `fetch` for multipart encoding. Native multipart
forms work too. Scripts can attach in-memory `Blob` and `File` objects.
See [file uploads](#file-uploads) for file selection and size limits.

On the playground, start the worker with `DOMWISP_ALLOW_POST=true make run`
to include the last step, which sends a generated text attachment.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#xhr"}
{"op":"fill","selector":"#note","value":"Hello"}
{"op":"click","selector":"#inspect-data"}
{"op":"click","selector":"#send-data"}
```

### Background requests

By default, actions such as `open` and `click` wait for pending fetch and XHR
callbacks, including requests started by those callbacks. Add
`"background":true` to return once the page scripts and event handlers finish.
The worker continues processing responses between commands in both timer modes.
Snapshots include `pendingRequests` while work is outstanding. Reading with
`snapshot`, `html` or `query` returns the current DOM immediately.

The playground sends two fetches and one XHR. Each endpoint waits half a second.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#parallel","background":true}
{"op":"waitFor","selector":"#batch-ready","timeout":3000}
{"op":"snapshot","selector":"#network"}
```

To try cancellation, send `{"op":"click","selector":"#abort"}` immediately
after starting the batch. The result shows “Requests cancelled”.

## File uploads

File access is off by default. On the playground, allow a directory and
enable POST for the final submission.

```sh
DOMWISP_UPLOAD_DIR=test-data/browser DOMWISP_ALLOW_POST=true make run
```

```jsonl
{"op":"open","url":"/"}
{"op":"upload","selector":"#files","path":"test-data/browser/login.html","filename":"sample.html"}
{"op":"snapshot","selector":"#selection"}
{"op":"click","selector":"#send-files"}
```

`upload` replaces the selection of an `input[type=file]` on the primary origin.
Use a `selector` or `ref`. Page scripts can read the selected files immediately
and react to `input` and `change`. The action itself does not submit the form.

Repeat `--upload-dir` to allow multiple directories. Relative paths resolve
from the worker's working directory. Absolute paths and `~/` work too.
The page receives a filename and file contents. Use `filename` to rename
an attachment without changing the source.

Enable remote sources separately with `--allow-external-uploads`. Downloads
use public HTTPS on port 443, check redirects and omit session cookies.
Use an actual public file URL in place of the example below.

```jsonl
{"op":"upload","ref":12,"url":"https://cdn.example.com/photo.jpg"}
{"op":"upload","ref":12,"files":[{"path":"~/Pictures/local.png"},{"url":"https://cdn.example.com/image","filename":"banner.jpg"}]}
{"op":"upload","ref":12,"files":[]}
```

Multiple files require a control with `"multiple":true`. An empty list clears
the selection. If a source fails, the previous selection stays in place.
The default limit is 10 MiB of file data per selection or request.
Multipart fields and headers have a separate 2 MiB budget.

In Go, configure `domwisp.UploadConfig` in `Config.Uploads`, then call
`session.Upload(ctx, ref, domwisp.UploadFile{Path: "photos/pic.jpg"})`
or `session.UploadSelector(ctx, "#files", files...)`.

## Navigation

Every command needs an `op`. The tables list the other fields.

| `op` | Required fields | Action |
| --- | --- | --- |
| `open` | `url` | Load an absolute URL or a relative path. |
| `snapshot` | None | Read the current page or a [section](#reading-long-pages) without reloading. |
| `back` | None | Restore the previous entry. |
| `forward` | None | Restore the next entry after going back. |
| `reload` | None | Fetch the current page again. |

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#cookies"}
{"op":"back"}
{"op":"forward"}
{"op":"back"}
{"op":"snapshot"}
```

History holds up to 100 entries. Back and forward skip direct POST responses.
Reload refuses to resubmit a POST.

Scripts share this history through `pushState`, `replaceState`, `back`,
`forward` and `go`. Same-document traversal preserves the DOM and refs,
updates `location` and fires `popstate`. Scripts can only push or replace URLs
on the current origin. Each entry allows up to 64 KiB of encoded state.

History and `structuredClone(value)` preserve cycles, shared references,
`Map`, `Set`, `Date`, `RegExp`, `BigInt`, buffers and typed arrays.
Cloning a function, DOM node or symbol value raises `DataCloneError`.
Transfer lists are unsupported. Click `#clone` on the playground, then
reload to see the saved draft's tags in `#route`.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#push-state"}
{"op":"click","selector":"#replace-state"}
{"op":"back"}
{"op":"forward"}
{"op":"snapshot","selector":"#route"}
```

## Refs and selectors

Controls, landmarks and query matches share the same numeric `ref` for each
element. Refs stay valid while the element remains in the current document.
After navigation or reload, use the refs from the new snapshot.

Responses omit generated CSS selectors by default. Add `"selectors":true`
to include them for one response. You can always send a CSS `selector` as input.

```jsonl
{"op":"open","url":"/"}
{"op":"snapshot","selectors":true}
{"op":"query","selector":"input","selectors":true}
```

| `op` | Required fields | Returns |
| --- | --- | --- |
| `query` | `selector` | Visible `matches` in document order. Add `ref` to search only inside that element. |
| `html` | None | Filtered markup in `html`. Pass a `selector` or `ref` to include one element and its children. |

On the playground, find the form in `landmarks`, then query its inputs.
Replace 4 with the form's ref and 6 with the name input's ref from `matches`.

```jsonl
{"op":"query","ref":4,"selector":"input"}
{"op":"fill","ref":6,"value":"Ada"}
{"op":"snapshot","ref":4}
{"op":"html","ref":4,"limit":500}
```

Both operations support `offset` and `limit`. For `query` these count elements
(50 by default, up to 200). For `html` they count characters as described below.
Inspection skips hidden elements, scripts, inline handlers, field values and
editable contents. Visible page text can still contain personal information.

In Go, use `session.Query(ctx, "input")`, `session.QueryWithin(ctx, formRef, "input")`
or `session.HTML(ctx, "#composer")`. For generated selectors, use
`session.Do(ctx, domwisp.Action{Op: "snapshot", Selectors: true})`.

## Reading long pages

Use `offset` and `limit` to read part of the visible text. Add a CSS `selector`
matching one element or a `ref` to read only that element and its children.

```jsonl
{"op":"open","url":"/"}
{"op":"snapshot","selector":"#composer","offset":0,"limit":40}
{"op":"snapshot","selector":"#composer","offset":40,"limit":40}
```

Each snapshot reports `totalLength` for the selected text. While `hasMore` is
true, keep the same scope and use the returned `offset + limit` as the next
offset. Join the chunks directly, including any spaces at their edges.

Offsets start at zero and count Unicode code points. The built-in maximum
`limit` is 16,000. Domwisp reduces the returned
limit if needed to fit 16,000 UTF-8 bytes without splitting a character.

The configured limit applies to snapshots and HTML. An explicit `limit`
overrides it for one response. Use `0` to request the built-in maximum.
`query` keeps its own element limit.

```jsonl
{"op":"snapshot","offset":0,"limit":2000,"selectors":false,"controlsLimit":10,"landmarksLimit":2}
{"op":"snapshot","offset":2000,"limit":2000}
```

In Go, use `SelectorsSet: true` or `LimitSet: true` to override a configured
default with `false` or `0`, respectively.

Snapshot pagination affects only `text`. Each page includes up to 200 controls
and 50 landmarks from the selected scope. Reading a snapshot does not scroll
or trigger lazy loading.

In Go, use `session.Do(ctx, domwisp.Action{Op: "snapshot", Selector: "#composer", Limit: 40})`.

## Scrolling

`scroll` moves the virtual viewport or a single element targeted by `ref` or
`selector`. For `down` (default), `up`, `left` and `right`, `amount` sets the
pixels per step. Omit it or send zero to move one viewport per step.
`top` and `bottom` ignore `amount`.

Each target starts with one viewport of vertical travel. When the page adds
content at the bottom, Domwisp allows another viewport of travel. The page's
scroll handler decides what to load. Domwisp estimates the bottom from DOM
changes without calculating CSS layout.

`element.scrollIntoView()` uses sibling order to estimate a position inside
the nearest virtual scroll container or the page. It dispatches a scroll
event when the position changes. Pixel alignment and smooth animation
are unavailable.

Use `steps` to repeat a scroll up to 24 times and receive one final snapshot.
Omitting `steps` or setting it to zero scrolls once. Each step waits for
pending fetch and XHR callbacks before the next one. With `"background":true`,
only the final step can return with requests pending. The steps share the
action's request budget and deadline. Scrolling stops when the target cannot
move further or a new document loads.

```jsonl
{"op":"open","url":"/"}
{"op":"scroll","selector":"#items","direction":"down","amount":500}
{"op":"scroll","selector":"#items","direction":"bottom","steps":5}
{"op":"snapshot","selector":"#feed"}
```

With the default 720 px viewport, the first scroll leaves all three playground
posts in place. The next command reaches the bottom five times and loads
posts 4 through 8. Scrolling either side panel leaves the feed alone.
Use `{"op":"snapshot","selector":"#feed-position"}` to check the current
position and bottom in pixels. Snapshots include loaded content even outside
the viewport, subject to pagination. `scrollX` and `scrollY` report nonzero
window offsets only.

In Go, use `session.Scroll(ctx, "down", 500)` for a single scroll or
`session.Do(ctx, domwisp.Action{Op: "scroll", Selector: "#items", Direction: "bottom", Steps: 5})`.

## Forms and keyboard

For a **target**, use either a numeric `ref` or a CSS `selector` matching one element.

| `op` | Required fields | Action |
| --- | --- | --- |
| `click` | Target | Follow a link, activate a button or toggle a checkbox. |
| `fill` | Target, `value` | Replace text in an input, textarea or `contenteditable` region. Use `""` to clear it. |
| `select` | Target, `value` | Choose an enabled option by its `value` from the control's `options`. |
| `press` | `key` | Send a key or shortcut to the focused element. An optional target focuses it first. |

Try this on the playground. The final snapshot shows the preview in `text`.

```jsonl
{"op":"open","url":"/"}
{"op":"fill","selector":"#name","value":"Ada"}
{"op":"select","selector":"#country","value":"US"}
{"op":"select","selector":"#topic","value":"support"}
{"op":"click","selector":"#notify"}
{"op":"fill","selector":"#message","value":"Hello from Domwisp"}
{"op":"press","key":"Control+Enter"}
```

Try `Escape` to clear the message, `Tab` to move focus to Preview and `Enter`
to activate it. Use `Shift+Tab` to move back.

## Waiting

| `op` | Required fields | Optional fields | Action |
| --- | --- | --- | --- |
| `wait` | None | `ms` | Advance JavaScript timers by the given duration. |
| `waitFor` | `selector` | `timeout` | Stop when a matching element exists in the DOM or return a timeout error. |

Both durations accept 0 to 60000 milliseconds and default to 0. With no
timeout, `waitFor` checks immediately. It returns as soon as the element
matches, even when other requests are pending.

Virtual timers are the default. Only `wait` and `waitFor` advance the page
clock, so agents can skip long delays. HTTP requests and XHR timeouts always
use real time. The following example uses virtual timers.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#load"}
{"op":"wait","ms":200}
{"op":"waitFor","selector":"#ready","timeout":1000}
```

The button schedules content after 500 ms. The first wait shows “Loading…”
and the second stops after another 300 ms when “Content ready” appears.

For a live page, start the worker with `DOMWISP_TIMERS=real make run` or
set `javascript.timers` to `"real"`. Timers keep running between commands.
In Go, set `cfg.JavaScript.Timers = "real"` before calling `domwisp.New`.

`setTimeout`, `setInterval`, `Date.now()` and `performance.now()` use the
page clock. `requestAnimationFrame` schedules callbacks for the next 16 ms frame.
`queueMicrotask` and promise handlers run before the next timer callback.
The playground stops its interval after three ticks.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#clock"}
{"op":"wait","ms":800}
{"op":"snapshot","selector":"#ticks"}
```

With real timers you can also wait a second between the click and snapshot
and skip the `wait` command.

## Login and storage

The sample config disables POST. For the login forms, exit the worker and run
the built binary with POST enabled on the playground.

```sh
./build/domwisp worker --origin https://domwisp.test.local --config config.example.json --allow-post
```

The cookie login sets `Secure` over HTTPS through Caddy. Use the local test
credentials below and reload to check that the login persists.
To test localStorage, repeat with `/login-with-to-local-storage`.

```jsonl
{"op":"open","url":"/login-with-cookies"}
{"op":"fill","selector":"[name=username]","value":"admin"}
{"op":"fill","selector":"[name=password]","value":"admin"}
{"op":"click","selector":"button[type=submit]"}
{"op":"reload"}
```

Cookies, localStorage and IndexedDB stay in the worker session. To keep them across runs,
add `--profile session.profile` and reuse the same `DOMWISP_KEY` (64 random hex
digits). Restarting the test server invalidates its login tokens.

By default, navigation stays on the configured origin. Add `--allow-external`
to follow public HTTPS links. `--allow-post` permits POST requests on the
starting origin, including requests from page scripts.
