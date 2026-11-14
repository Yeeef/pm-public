`pm service status` now shows how the search index is doing, and `pm show` says when it is due for its next stage.

### Added

- `pm service status` prints the search index's measures inside the pm service beside their limits: a search's p50
  over the last 100 searches (limit 50 ms), the first search after the service started, which builds the index
  (limit 1 s), and the index's heap, an upper bound (limit 300 MB). Before the first search after a start it says
  no index is built yet.
- `pm show` adds one warning line while one of those limits is crossed, naming it and pm's Search index design
  page; it adds nothing while the index is under them.
