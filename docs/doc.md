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

Send one JSON object per line. Start with `open`. Each response is a page
snapshot with `url`, `status`, `title`, `text` and `controls`, or an `error`.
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

## Reading long pages

Use `offset` and `limit` to read part of the visible text. Add a CSS `selector`
matching one element or a control `ref` to read only that element and its children.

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

Pagination affects only `text`. Each page includes up to 200 controls from
the selected scope. Reading a snapshot does not scroll or trigger lazy loading.

In Go, use `session.Do(ctx, domwisp.Action{Op: "snapshot", Selector: "#composer", Limit: 40})`.

## Forms and keyboard

For a **target**, use either a numeric `ref` from the latest snapshot or a CSS
`selector` matching one element. If Preview has ref 8, `{"op":"click","ref":8}`
and `{"op":"click","selector":"#show"}` do the same thing. Refs change when
you navigate or reload.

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
