# Releasing UptimeHub

Releases follow [Semantic Versioning](https://semver.org): `v0.1.0`,
`v0.2.0`, `v0.2.1`. From 1.0 on, only a major release may break what
[docs/stability.md](docs/stability.md) promises. Something that will go away in
the next one keeps working until then, and is listed under **Deprecated** in the
changelog.

One tag publishes everything:

| What | Where | Built by |
|------|-------|----------|
| Container images `uptimehub-master` and `uptimehub-agent` (amd64 and arm64) tagged `X.Y.Z` and `X.Y` | `ghcr.io/stealthy-developer/` | CI workflow (`docker` job) |
| Helm charts `uptimehub` and `uptimehub-agent`, version `X.Y.Z` | `oci://ghcr.io/stealthy-developer/charts` | Release workflow |
| GitHub release with notes from `CHANGELOG.md` and the chart packages attached | Releases page | Release workflow |

## Steps

1. **Prepare a release PR** from `main`:
   - In `CHANGELOG.md`, move the entries under `[Unreleased]` into a new
     `## [X.Y.Z] - YYYY-MM-DD` section (today's date) and update the compare
     links at the bottom.
   - Set `version` and `appVersion` to `X.Y.Z` in
     `deploy/helm/uptimehub/Chart.yaml` and
     `deploy/helm/uptimehub-agent/Chart.yaml`.
   - Set `"version"` in `frontend/package.json` (and the two matching lines at
     the top of `frontend/package-lock.json`) to `X.Y.Z`.
2. **Merge it** once CI is green.
3. **Tag the merge commit and push the tag:**

   ```bash
   git checkout main && git pull
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

4. **Watch the Actions tab.** The Release workflow stops with an error if the
   chart versions or the changelog don't match the tag; fix them in a new PR,
   delete the tag (`git push --delete origin vX.Y.Z`) and tag again.
5. **Check the result:** the release page has notes and two `.tgz` files, and

   ```bash
   helm show chart oci://ghcr.io/stealthy-developer/charts/uptimehub --version X.Y.Z
   docker pull ghcr.io/stealthy-developer/uptimehub-master:X.Y.Z
   ```

   both work without signing in. After the very first release, set each new
   package to **Public** (see [MAINTAINING.md](MAINTAINING.md), or
   your GitHub profile's **Packages** tab).

## Pre-releases

Tag `vX.Y.Z-rc.1` to publish a release candidate. It is marked as a
pre-release on GitHub; Helm only installs it when asked for that exact version.

## Optional: Artifact Hub

To list the charts on [Artifact Hub](https://artifacthub.io), add a Helm
repository there of kind OCI with the URL
`oci://ghcr.io/stealthy-developer/charts/uptimehub` (and one for
`uptimehub-agent`).
