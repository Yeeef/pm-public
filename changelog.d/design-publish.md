A design page's draft can now be published before its sprint closes, with the reason recorded in the sprint.

### Added

- `pm design publish <slug> --sprint ID --reason '…'` publishes the open sprint's drafts of one design page now, as
  `pm sprint close` would: from every worktree, every `drafts/` branch and the other clones' fetched drafts, with
  the close's overlap and conflict refusals and its hold of the page's covers patterns to the remote's main. One
  records commit holds the page and a sprint decision of source agent with the reason. The sprint's other pages
  stay drafts; its close does not publish the page again, and a later edit of the page in the sprint is a new
  draft that the close publishes, or drops with `--discard` to keep the early text.
