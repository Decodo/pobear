# pobear agent skill

A Claude Code plugin with one skill that teaches your agent when and how to use [pobear](https://github.com/Decodo/pobear), the open-source web scraping CLI and MCP server from Decodo. With it, the agent reaches for pobear instead of `curl` or a paid scraping API when it needs a web page as Markdown, specific fields from a page, or a small, scoped crawl. The skill also gives it ready-made recipes: main-content Markdown, CSS extraction, a scoped crawl written to a file, falling back to Decodo when a page is blocked, and finding a page by name.

## Install

```sh
/plugin marketplace add Decodo/pobear
/plugin install pobear@pobear
```

## What the skill runs, sends and fetches

The plugin contains only instructions (`skills/pobear/SKILL.md`). It has no code, hooks or MCP server of its own. Following it, the agent may:

- Run the `pobear` binary on your machine. If pobear isn't installed, the skill suggests the installer from `https://raw.githubusercontent.com/Decodo/pobear/main/install.sh` or a release from `https://github.com/Decodo/pobear/releases`.
- Fetch the web pages you ask about, directly from your machine.
- Send page URLs or search terms to the Decodo scraping API, only when you or the agent pass `--provider decodo` (or `--ladder` with it). This needs your own Decodo token, which the skill asks you to set; it tells the agent never to read the stored credential.

## License

MIT
