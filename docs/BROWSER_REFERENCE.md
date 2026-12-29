# pobear browser reference (spec)

The authoritative rulebook for browser manifests: the YAML files that describe the
browsers `fetch.browser`, `--browser`, ladder steps such as `local+chrome` and the wizard's
`Browser` row can use. How a
job behaves once it loads pages in a browser (waiting, headers, cookies, redirects)
is in `JOB_SPEC_REFERENCE.md` §4.

There are two kinds of browser:

| Kind | Declared by | How pobear uses it |
|---|---|---|
| Chromium-based | no `command` | starts it without a window and controls it directly |
| anything else | `command` | starts an **adapter**, a program that controls the browser, and talks to it over stdin and stdout (§4) |

---

## 1. Adding a browser

`chrome` is built in: it uses the Chrome or Chromium installed on the machine. To add
another browser, put its manifest in `~/.pobear/browsers/` (or the directory named by
`$POBEAR_BROWSERS_DIR`):

```sh
mkdir -p ~/.pobear/browsers
cp brave.yaml ~/.pobear/browsers/
pobear scrape https://example.com --browser brave
```

- Files ending in `.yaml` or `.yml` are read; subdirectories are not.
- The name comes from `name`, not from the file name. Two files with the same name are
  an error.
- A manifest named `chrome` **replaces** the built-in one.
- A new manifest **inherits nothing** from `chrome`. Copy the lines you want to keep
  from [`browsers/chrome.yaml`](../browsers/chrome.yaml).
- One invalid file stops every job that uses a browser, `chrome` included, with exit
  `5` and the file's name. Jobs without a browser don't read these files.

A manifest names a program that pobear runs, so only add ones you trust.

## 2. Keys

| Key | Kind | Default | Rule |
|---|---|---|---|
| `name` | both | required | lowercase letters, digits, `-` and `_`, starting with a letter or digit; not `off` |
| `env` | both | `{}` | environment variables added to pobear's own; values are strings, so quote numbers |
| `executable` | Chromium | the installed Chrome or Chromium | a full path, or a command on `PATH`; `~` isn't expanded |
| `args` | Chromium | `[]` | command-line flags, each starting with `--` |
| `cdp.userAgent.replace` | Chromium | `{}` | text to replace in the browser's own User-Agent, as `old: new` |
| `command` | adapter | required | the program and its arguments, as a list |
| `settings` | adapter | `{}` | any values the adapter understands; sent to it as JSON in `init` |
| `concurrency` | adapter | `1` | how many pages the adapter handles at once |

Any other key is an error, and so is a key of the other kind.

## 3. Chromium-based browsers

```yaml
name: brave
executable: /Applications/Brave Browser.app/Contents/MacOS/Brave Browser
args:
  - --window-size=1920,1080
  - --disable-blink-features=AutomationControlled
cdp:
  userAgent:
    replace:
      "HeadlessChrome/": "Chrome/"
```

On Linux the executable is usually `brave-browser`.

- The browser starts without a window, with an empty temporary profile that is removed
  when the job ends. Your own profile, cookies and logins aren't used.
- Without the `replace` entry, a browser running without a window can call itself
  `HeadlessChrome`, which some sites block.
- The proxy comes from the job (`--proxy`, `fetch.proxy`), not from `args`.
  A SOCKS proxy with a username and password isn't supported by Chromium; use the
  proxy's `http://` address.
- The browser makes some requests of its own, to Google for example, and they go through
  the job's proxy too. pobear turns off the ones it can.
- A Firefox-based browser can't be used this way; it needs an adapter.

## 4. Browsers with an adapter

```yaml
name: my-browser
command: [python3, adapter.py]
settings:
  language: en-US
concurrency: 1
```

The adapter runs in the manifest's directory, so `adapter.py` here is
`~/.pobear/browsers/adapter.py`. pobear starts it once per job, before the first page.
On a ladder of steps, it's started once for each step that names it, when a page first
gets there.

### 4.1 Messages

Every message is one JSON object on one line. pobear writes requests to the adapter's
stdin; the adapter writes one reply to stdout for each, with the same `id`. With
`concurrency` above 1, replies can come in any order.

```
→ {"id":1,"op":"init","settings":{"language":"en-US"},"proxy":"http://user:pass@proxy.example:8080"}
← {"id":1}
→ {"id":2,"op":"open","url":"https://example.com","headers":{"X-Team":"a"},"timeoutMs":30000}
← {"id":2,"page":"p1","status":200,"url":"https://example.com/","headers":{"content-type":"text/html"},"html":"<html>…"}
→ {"id":3,"op":"snapshot","page":"p1"}
← {"id":3,"status":200,"url":"https://example.com/","headers":{"content-type":"text/html"},"html":"<html>…"}
→ {"id":4,"op":"close","page":"p1"}
← {"id":4}
```

| `op` | Fields | What the adapter does |
|---|---|---|
| `init` | `settings`, `proxy` | starts the browser; must reply within 60 seconds |
| `open` | `url`, `headers`, `timeoutMs` | loads the URL in a new page and replies with the page's id and its current state |
| `snapshot` | `page` | replies with the page's state **now**, without loading it again |
| `close` | `page` | closes the page |

Requests leave out fields that are empty: no `proxy` means a direct connection.

A page's state, in the replies to `open` and `snapshot`:

| Field | Meaning |
|---|---|
| `page` | `open` only, required: any text that identifies the page |
| `status` | HTTP status of the page itself |
| `url` | required: the page's address after redirects |
| `headers` | the page's response headers; join repeated ones, such as `set-cookie`, with a newline |
| `html` | the document as it is now, after its JavaScript has run; content in shadow DOM only counts if the adapter puts it into this HTML |

pobear asks for a `snapshot` every second while a page looks unfinished: near-empty, a
challenge page, or missing the `expect` element.

### 4.2 Errors

```
← {"id":2,"error":{"kind":"timeout","message":"page didn't load in 30 s"}}
```

| `kind` | Use it when |
|---|---|
| `timeout` | the page took longer than `timeoutMs` |
| `auth` | the proxy refused the login |
| anything else, or none | the page couldn't be loaded |

An HTTP error such as `404` isn't one of these: reply with its `status` and `html`. An
error in the reply to `init` ends the job with exit `5` before any page is requested; on
a ladder of steps, it fails the pages that reach the step.
Messages can end up in the output, so leave out passwords. pobear removes the proxy
login itself.

### 4.3 Rules for adapters

- **Print only replies to stdout.** Any other line there stops the adapter. Send logs
  to stderr; pobear shows the end of them if the adapter exits early.
- **Flush stdout after every reply**, or pobear keeps waiting for it.
- **Exit when stdin closes**, and close the browser first. An adapter that is still
  running 3 seconds later is killed, and so are the programs it started. Programs that
  outlive the adapter are killed within a second or so, after a crash too.
- **Send `headers` only to the requested host and its subdomains**, never to other
  domains the page loads from or redirects to. pobear can't check this.
- **Answer dialogs** such as `alert()`, or the page stays stuck until its timeout.
- **Use `proxy` for everything**, or reply to `init` with an error if you can't.
- **Report the final `url`.** In a crawl it is checked against the crawl's rules
  after the page has loaded; redirects on the way there aren't checked. (For
  Chromium-based browsers, pobear checks each redirect before following it.)

### 4.4 Example

This adapter shows the protocol with nothing but Python's standard library. It sends a
plain HTTP request, so it **doesn't run JavaScript**: a real adapter would call its
browser in `load` and read the page again in `snapshot`.

```python
import json
import sys
import urllib.error
import urllib.request


class Redirects(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        request = super().redirect_request(*args)
        if request:
            first, host = request.origin_req_host, request.host.split(":")[0]
            if host != first and not host.endswith("." + first):
                request.headers.clear()
        return request


pages = {}
opener = None
language = "en-US"


def init(request):
    global opener, language
    language = request.get("settings", {}).get("language", language)
    proxy = request.get("proxy")
    if proxy and not proxy.startswith("http"):
        raise ValueError("only http proxies are supported")
    proxies = {"http": proxy, "https": proxy} if proxy else {}
    opener = urllib.request.build_opener(Redirects, urllib.request.ProxyHandler(proxies))
    return {}


def load(request):
    headers = {"Accept-Language": language, **request.get("headers", {})}
    timeout = request.get("timeoutMs", 30000) / 1000
    try:
        response = opener.open(urllib.request.Request(request["url"], headers=headers), timeout=timeout)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        names = {name.lower() for name in response.headers}
        return {
            "status": response.status,
            "url": response.url,
            "headers": {name: "\n".join(response.headers.get_all(name)) for name in names},
            "html": response.read().decode(response.headers.get_content_charset("utf-8"), "replace"),
        }


def open_page(request):
    page = f"p{request['id']}"
    pages[page] = load(request)
    return {"page": page, **pages[page]}


def snapshot(request):
    return pages[request["page"]]


def close(request):
    pages.pop(request["page"], None)
    return {}


operations = {"init": init, "open": open_page, "snapshot": snapshot, "close": close}

for line in sys.stdin:
    request = json.loads(line)
    try:
        reply = operations[request["op"]](request)
    except Exception as error:
        timed_out = isinstance(getattr(error, "reason", error), TimeoutError)
        reply = {"error": {"kind": "timeout" if timed_out else "network", "message": str(error)}}
    print(json.dumps({"id": request["id"], **reply}), flush=True)
```

Save it as `adapter.py` next to the manifest at the top of this section, then run
`pobear scrape https://example.com --browser my-browser`.

## 5. Good to know

- **A newly installed browser** can show a dialog the first time it runs, which keeps it
  from starting. Open it once yourself before using it here.
- **`No usable sandbox` on Linux:** Chromium runs pages in a sandbox to protect your
  machine from them. Many containers don't allow that, and neither does Ubuntu 23.10 or
  newer for a Chromium that wasn't installed as a package. As root it is switched off
  automatically. As another user, add a manifest with `args: [--no-sandbox]` next to the
  lines of `browsers/chrome.yaml`, if you trust the pages or the container.
- **Content that appears late:** pobear waits up to 10 seconds for the page's unanswered
  requests (`JOB_SPEC_REFERENCE.md` §4), but can't know about anything later. Name an
  element of the finished page with `--expect '<selector>'`, and the page has until
  `--timeout` to show it.
- **Dialogs** a page opens are answered right away: `alert()` with OK, `confirm()` and
  `prompt()` with Cancel. (Chromium-based browsers; an adapter answers them itself.)
- **Web components:** content in shadow DOM is put in place inside its element, as a
  visitor sees it, so `my-app h1` selects a heading that `<my-app>` shows. Components
  with a closed shadow root can't be read. (Chromium-based browsers.)
- **Files** such as JSON, CSV or PDF come back as they do without a browser, and aren't
  saved to the downloads folder (`JOB_SPEC_REFERENCE.md` §4). (Chromium-based browsers.)
- **Scripts stay in the page:** the default output is the whole document, `<script>`
  tags included, so text a script inserts can appear twice: as data in the script and
  as HTML. `--extract markdown` and `--css` give you only the content.
- **Cookies are shared** by all pages of one job and gone when it ends.
- **A `User-Agent` in `headers`** changes the header but not what the page's JavaScript
  sees; sites can detect the mismatch.
- **Stopping a run** with Ctrl-C closes the browser and removes its temporary profile.
  Killing pobear (`kill -9`), or closing its output early, as in
  `pobear crawl … | head -1`, can leave a `chromedp-runner…` folder in the system's
  temporary directory. It's safe to delete once the run has ended.
