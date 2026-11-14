Opening a sprint and asking the owner now show the earlier work most related to it, so an agent sees prior
decisions without having to think of searching.

### Added

- `pm sprint open`, `pm decision need` and `pm action need` end their output with `pm search`'s top 5 hits for
  the words of the sprint's title, the need's title and question, or the action's title, under the line
  `possibly related prior work …`, in `pm search`'s line format, then `more: pm search <words>`. The item the
  command creates is never its own hit, nor is the sprint or task a need is raised under (and that task's
  sprint); with no hit nothing is added; a failed search prints one line naming the
  error, and the write stays done. A PR review (`pm action need --pr`), `pm task add` and `pm task claim` print no
  hits.
