# Stuarty site

The public site of Stuarty: a landing page at `/` and the documentation under `/docs/`. It is static HTML built with Astro (`output: "static"`, directory `out/`) and published to GitHub Pages by `.github/workflows/site.yml`. No server, no external script, font or analytics.

The shell is copied from the vukem documentation site (`vukem/site/`, the template of vukem.dev/docs) as SDD-010 section 1 describes. It was copied from vukem commit `c9a3fcca` (the last commit that touched `site/` in the vukem clone at `c4949ed0`, the head of its pull request 222).

## Run it

```sh
bun install --frozen-lockfile
bun run dev        # http://localhost:3000/
bun run build      # static export to out/
bun run preview
```

The site is served under the base path of its address. `SITE_URL` (default `https://stuarty.com`, a custom domain on GitHub Pages, so the base is `/`) sets both the address and the base path; an address with a path (a project site) sets that path as the base. Every internal link goes through `withBase` in `lib/site.ts` or the `Link` component.

## Checks

| Command | What it checks |
| --- | --- |
| `bun run lint` | ESLint |
| `bun run check:mdx` | every page compiles, its components exist, its `/docs/` links resolve |
| `bun run build` then `bun run check:built` | only static files; no resource from another origin; every root-relative link carries the base path |
| `bun run test:scripts`, `bun run test:site` | the script tests |
| `bun run test:browser` (after `bun run build`; needs `bun install` in `web/`) | the landing in headless Chromium: every product image follows the theme, and the zoom dialog (mouse, keyboard, focus, blur, axe) |
| `bun run check:last-updated` | every docs page has a "Last updated" date at least as new as its last commit |

## Recapture the landing images

The product images of the landing page are screenshots of the desktop app over a real `stuarty serve` on a throwaway demo workspace (Windows only). Build the server binary and a debug build of `desktop/app`, then run `bun scripts/capture-landing.ts --bin <stuarty> --app <stuarty-desktop.exe> --work <empty folder> [--port 9751] [--only <screen>,...]` from `site/` (set `STUARTY_FFMPEG` to the LGPL FFmpeg). Name a `--work` folder whose path holds no personal name. The seed phase empties `--work`, so the script refuses a folder it did not make, and it drops every other `STUARTY_*` variable so it never reaches your own workspace, server or keychain. The demo dates are counted from the day of the capture. It seeds the demo, photographs the app window on each screen in both themes (`scripts/capture-window.ps1`) and encodes `.webp` and `.avif` at 1600 and 960 px into `public/landing/`. The clicks of each screen are pixel positions in the 1600 x 1000 window: check the pictures after a change of layout. Update `public/landing/CREDITS.txt` when a screen changes.

## Add a docs page

1. Create `content/docs/<dir>/<slug>.mdx` with `title` and `description` front matter.
2. List the slug in `content/navigation.ts`.
3. Run `bun run check:mdx`.
4. After the commit, run `bun run last-updated` (needs the full git history) and commit `content/last-updated.json`. Never edit it by hand.

## Status

The site is in English only: there is no language switcher and no translation check. The old `/pt-br/...` addresses redirect to the English pages (`redirects` in `astro.config.mjs`). The generated reference is written by `bun run reference`.
