# Using themes

- **Picking a look.** The Theme button in the header opens the theme menu: every installed theme,
  a Light / Dark / System control (System follows the OS), the accent swatches for a theme with a
  free accent (or a Variant picker for a theme with named variants), and an Effects switch for the
  theme's animated effects. Effects start on unless your system asks for less motion. The choice
  is kept in this browser. A fresh install starts on Default in System mode.
- **Built-in looks.** Default, Neon, Matrix and CRT are built in; CRT has Green, Amber and White
  variants. Under reduced motion with Effects on, CRT's scanlines and vignette still draw, its
  flicker never does, and Matrix's rain draws one still frame. The rain's glyph font,
  `src/effects/fonts/matrix-code/`, is SIL OFL 1.1, not this repo's license.
- **Reduce transparency.** With the system's Reduce transparency setting on (System Settings,
  Accessibility, Display on a Mac), glass cards, the top bar and the session footer turn plain,
  nothing frosts and no wallpaper is drawn, in any theme. Chrome reads the setting itself, and
  Conn.app passes the Mac's setting to its window. Safari does not read it yet, so there a glass
  theme stays glass.
- **Where themes live.** A theme is a folder with a `theme.json` and, optionally, a `theme.css`.
  The built-in themes are in `themes/` in this repo. Your own go in
  `~/.config/conn/themes/<id>/` (`$CONN_DATA/themes` when `CONN_DATA` is set) and show up without
  a rebuild. A theme of your own with a `theme.css` asks before it is used the first time, and
  again when the file changes; a built-in's never does. To write one, see
  [Writing a theme](themes.md).

## The gallery

The Themes page lists themes from a public GitHub repo (`claytoncasey01/conn-themes` by default)
and installs, updates and uninstalls them. `CONN_THEME_INDEX=owner/repo` points it at another
repo, and a value that is
neither `owner/repo` nor one of the off-values below falls back to the default repo.

Because a theme is somebody else's file, here is everything the gallery touches:

- **What it reads.** `https://raw.githubusercontent.com/<themeIndex>/...` and nothing else, with
  plain GETs that carry no token, no cookie and nothing of yours: the index
  (`/main/index.json`) when the Themes page opens, and one theme file at the commit the index pins
  when you click Install or Update. A redirect is never followed, a read gives up after 10 seconds,
  and the index is read at most once a minute, however many tabs are open.
- **What it accepts.** An index or theme file over its size cap is refused whole, and an entry
  with a bad id, commit, hash or manifest is dropped. An install refuses a file that does not hash
  to the index's `sha256` or fails the same checks as a theme of your own, contrast included. A
  gallery theme is `theme.json` alone: no stylesheet of its own is ever served.
- **What it writes.** Install and Update write `<dataDir>/themes/<id>/theme.json` and
  `.source.json` (the repo, the commit, the hash and the time), through a temporary folder renamed
  into place, so a failure leaves the old theme as it was. An Update moves the old folder aside as
  `.tmp-<id>-...-old-...` and removes it once the new one is in place. They never replace a folder
  of yours that has no `.source.json`, or a built-in's id.
- **What it removes.** Uninstall removes only a real folder that has a `.source.json` file; a
  folder of your own, a link or anything else is refused.
- **Previews** are drawn from the index's tokens in sandboxed frames (no scripts, no network). The
  install and uninstall requests need the `x-conn: 1` header, as the other POSTs do.
- **Turning it off.** `CONN_THEME_INDEX=off` turns all of it off: nothing is fetched, the page says
  the gallery is off, and the install and uninstall routes answer 404. Themes already installed
  stay. The values that turn it off are
  `off` (or `false`, `0`, `none`, `no` or `disabled`, in any case).
