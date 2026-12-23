# Maintaining UptimeHub

Notes for maintainers: one-time repository setup, labels, triage and reviews.
Contributors don't need any of this; see [CONTRIBUTING.md](CONTRIBUTING.md).

## One-time repository setup

These are GitHub settings, so they can't be changed by a pull request.

**Settings → General**

- [ ] Description: `Uptime monitoring and a status page that live inside your Kubernetes clusters`
- [ ] Topics: `kubernetes`, `monitoring`, `uptime`, `status-page`, `uptime-monitor`, `self-hosted`, `golang`, `nextjs`, `helm`, `devops`, `sre`
- [ ] Social preview: upload `docs/images/social-preview.png`
- [ ] Features: turn on **Discussions** (the issue forms link to it)
- [ ] Pull Requests: allow **squash merging** and turn on **Automatically delete head branches**

**Settings → Code security**

- [ ] **Private vulnerability reporting**: on (SECURITY.md relies on it)
- [ ] Dependabot alerts and security updates: on

**Settings → Branches** (or Rules → Rulesets): protect `main`

- [ ] Require a pull request before merging
- [ ] Require status checks to pass: the `Go master/agent (build + test)`,
      `Master (database tests)`, `Frontend (typecheck + build + audit)` and
      `Helm chart (lint)` jobs
- [ ] Block force pushes

**Packages**

- [ ] After the first push to `main` or the first release, open each package
      (`uptimehub-master`, `uptimehub-agent`, and the Helm charts) under your profile's **Packages** tab, and set its visibility to
      **Public** so anyone can pull it.

## Labels

Create these once (with the [GitHub CLI](https://cli.github.com)):

```bash
gh label create "good first issue" --color 7057ff --description "Small, well-described, good for newcomers" --force
gh label create "help wanted"      --color 008672 --description "Bigger tasks we'd love help with" --force
gh label create "needs-triage"     --color fbca04 --description "Not looked at by a maintainer yet" --force
gh label create "bug"              --color d73a4a --description "Something doesn't work" --force
gh label create "enhancement"      --color a2eeef --description "New feature or improvement" --force
gh label create "documentation"    --color 0075ca --description "Docs only" --force
gh label create "area/agent"       --color c5def5 --force
gh label create "area/master"      --color c5def5 --force
gh label create "area/frontend"    --color c5def5 --force
gh label create "area/helm"        --color c5def5 --force
gh label create "dependencies"     --color 0366d6 --description "Dependabot updates" --force
gh label create "go"               --color 00ADD8 --force
gh label create "frontend"         --color f1e05a --force
gh label create "ci"               --color 000000 --force
gh label create "docker"           --color 2496ED --force
```

## Starter issues

A handful of open, well-described issues makes it much easier for a first
contributor to start. Good candidates:

- `good first issue`: add another alert channel, such as Mattermost or Pushover
  (copy `sendNtfy` in `master/internal/notifier/chat.go`)
- `good first issue`: `monitoring.timeout` and `monitoring.retries` discovery annotations
  (next to `monitoring.interval`)
- `help wanted`: the status page in other languages
- `help wanted`: response time chart per service on the status page
- `help wanted`: a check that looks for a word in the answer of a website
- `help wanted`: a tool to move from the data file to PostgreSQL

For each, say what to change, where in the code, and how to test it.

## Triage

- New issues get `needs-triage`. Reply within a few days, add an `area/*`
  label, and remove `needs-triage`.
- Close duplicates with a link to the original.
- Move open-ended questions to Discussions.

## Reviewing pull requests

- CI must be green. `govulncheck` can go red because of a new advisory that
  isn't caused by the PR; bump the dependency in a separate PR.
- Check that behavior changes have tests and docs.
- Squash-merge with a Conventional Commit title, since it becomes the changelog entry.
- Thank the contributor. First-time contributors who feel welcome come back.
