`pm search` answers about five times faster: the pm service keeps its index in memory and catches it up at each
search, with the same results as before.

### Changed

- `pm search` asks the pm service, which answers from an index it builds at the first search after it starts and
  catches up at each search to the record files and the work store as they are then, so a write that ended before
  the search is in its answer. A search takes about 40 ms instead of about 220 ms on a store of 250 records and
  1,000 items; the first one after the service starts takes about as long as a search did before. The results are
  the same, byte for byte. No file holds the index: a restart builds it again. With the service down, `pm search`
  refuses with `run pm service restart`, as every command does.
