pm now downloads its releases from the public repo Yeeef/pm-public, since Yeeef/pm, where pm is developed, is private.

### Changed

- `install.sh` and the launcher download a release from Yeeef/pm-public with no token. When that fails, they try
  again through the GitHub API of Yeeef/pm with a token from `$GH_TOKEN` or `gh auth token`, as before. Only Yeeef/pm
  holds the releases from before Yeeef/pm-public existed, so on a machine that has not downloaded such an older pin
  yet, the launch needs a token that can read Yeeef/pm.
- `pm doctor` asks Yeeef/pm-public for the latest release with no token, then Yeeef/pm with a token.
- The install lines in `pm init`, `pm doctor`, upgrade guides, the errors that list the releases and `.pm/README.md`
  name Yeeef/pm-public. `pm upgrade` rewrites `.pm/README.md` with the new line.
