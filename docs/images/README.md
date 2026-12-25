# Images

The PNG screenshots here come from the real app running on the demo data
(`master/cmd/demo`), captured by
[`scripts/screenshots/capture.mjs`](../../scripts/screenshots/capture.mjs).
Please don't edit them by hand.

To refresh them:

- **In a pull request from this repository:** put `[update screenshots]` in
  your latest commit message. The
  [Screenshots workflow](../../.github/workflows/screenshots.yml) commits new
  images to your branch.
- **From a fork, or any time:** every run of the workflow uploads the images
  as a `screenshots` artifact you can download from the run page.
- **Locally:** `make demo`, then
  `cd scripts/screenshots && npm ci && npx playwright install chromium && npm run capture`.

| File | Used for |
|------|----------|
| `status-page.png` | README hero image |
| `status-page-full.png` | The whole status page |
| `status-page-branded.png` | The status page with its own name, logo and color |
| `status-page-de.png`, `status-page-ur.png` | The status page in German and in Urdu |
| `status-copy.png`, `status-copy-old.png`, `status-copy-ur.png` | The copy of the status page: new, out of date, and out of date in Urdu (needs `COPY_URL`) |
| `subscribe.png`, `admin-subscribers.png` | Signing up for news by email, and who has (needs `MAIL_URL`) |
| `admin-answer.png`, `admin-bulk.png` | Parts of the services page: what a good answer looks like, and several services at once |
| `admin-scope.png`, `admin-unheard.png` | Parts of the admin: what an alert channel hears about, and the notice when nobody would hear about a service |
| `admin-*.png` | README screenshot gallery |
| `benchmark-memory.png` | Chart in [benchmarks.md](../benchmarks.md), drawn from its table |
| `social-preview.png` | GitHub social preview (1280×640, upload in repository settings) and link previews |
| `logo.svg` | Logo |
