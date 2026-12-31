# How the site goes live

Actions → **Release** → Run workflow, on `main`: "release a version", and the version (`v1.0.0`). GitHub builds the image once and
the server starts it; if the public address does not answer with the new version, the one before comes back by itself. The same
button goes back to the version before.

The server's tools and the settings live in the owner's private repository `infrastructure`; `tools/release/` and `release.yml` are
copies of its templates. After a change to `style.css` or `script.js` in `apps/site/`, make the `.min` files again and raise `?v=` in `index.html`:
only the `.min` files are served.
