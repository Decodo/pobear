# pobear agent skill

A Claude Code plugin with one skill that teaches your agent when and how to use [pobear](https://github.com/Decodo/pobear), the open-source web scraping CLI and MCP server from Decodo. With it, the agent reaches for pobear instead of `curl` or a paid scraping API when it needs a web page as Markdown, specific fields from a page, or a small, scoped crawl. The skill also gives it ready-made recipes: main-content Markdown, CSS extraction, JavaScript pages in your own Chrome, a scoped crawl written to a file, falling back to Decodo when a page is blocked, and finding a page by name.

## Install

```sh
/plugin marketplace add Decodo/pobear
/plugin install pobear@pobear
```

## What the skill runs, sends and fetches

The plugin contains only instructions (`skills/pobear/SKILL.md`). It has no code, hooks or MCP server of its own. Following it, the agent may:

- Run the `pobear` binary on your machine. If pobear isn't installed, the skill suggests the installer from `https://raw.githubusercontent.com/Decodo/pobear/main/install.sh` or a release from `https://github.com/Decodo/pobear/releases`.
- Fetch the web pages you ask about, directly from your machine. For pages that need JavaScript, pobear can start the Chrome or Chromium you have installed, without a window and with a temporary profile, and closes it when the run ends. The skill tells the agent not to install a browser without asking you.
- Send page URLs or search terms to the Decodo scraping API, only when you or the agent pass `--provider decodo` (or `--ladder` with it). This needs your own Decodo token, which the skill asks you to set; it tells the agent never to read the stored credential.
- Send usage stats to PostHog (EU), only if you turned them on in pobear. They are off by default, and the skill tells the agent not to turn them on. See [what they contain](https://github.com/Decodo/pobear/blob/main/docs/TELEMETRY.md).

## License

MIT
