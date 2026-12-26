# Domwisp worker

From the repository root, start the playground at [localhost:9090](http://localhost:9090/).

```sh
python3 test-data/server.py
```

In a second terminal, start a worker. The two login forms need `--allow-post`.

```sh
make build
./build/domwisp worker --origin http://localhost:9090 --allow-post
```

Send one JSON object per line. Start with `open`. Most commands return a
snapshot with `url`, `status`, `title`, `text` and `controls`. Failed commands
return an `error`.
The worker keeps the same session until you close its input with Ctrl+D.

## Navigation

Every command needs an `op`. The tables list the other fields.

| `op` | Required fields | Action |
| --- | --- | --- |
| `open` | `url` | Load an absolute URL or a relative path. |
| `snapshot` | None | Read the current page or a [section](#reading-long-pages) without reloading. |
| `back` | None | Load the previous page. |
| `forward` | None | Load the next page after going back. |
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

Offsets start at zero and count Unicode code points. The default and maximum
`limit` is 16,000. A zero limit uses the default. Domwisp reduces the returned
limit if needed to fit 16,000 UTF-8 bytes without splitting a character.

Snapshot pagination affects only `text`. Each page includes up to 200 controls
and 50 landmarks from the selected scope. Reading a snapshot does not scroll
or trigger lazy loading.

In Go, use `session.Do(ctx, domwisp.Action{Op: "snapshot", Selector: "#composer", Limit: 40})`.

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

Both durations use virtual milliseconds from 0 to 60000 and default to 0.
With no timeout, `waitFor` checks immediately. Network requests take real time.

```jsonl
{"op":"open","url":"/"}
{"op":"click","selector":"#load"}
{"op":"wait","ms":200}
{"op":"waitFor","selector":"#ready","timeout":1000}
```

The button schedules content after 500 ms. The first wait shows “Loading…”
and the second stops after another 300 ms when “Content ready” appears.

## Login and storage

Use the local test credentials below. Reload to check that the login persists.
To test localStorage, repeat with `/login-with-to-local-storage`.

```jsonl
{"op":"open","url":"/login-with-cookies"}
{"op":"fill","selector":"[name=username]","value":"admin"}
{"op":"fill","selector":"[name=password]","value":"admin"}
{"op":"click","selector":"button[type=submit]"}
{"op":"reload"}
```

Cookies and localStorage stay in the worker session. To keep them across runs,
add `--profile session.profile` and reuse the same `DOMWISP_KEY` (64 random hex
digits). Restarting the test server invalidates its login tokens.

By default, navigation stays on the configured origin. Add `--allow-external`
to follow public HTTPS links. `--allow-post` permits POST requests on the
starting origin, including requests from page scripts.
