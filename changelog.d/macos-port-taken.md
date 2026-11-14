On macOS, pm no longer starts its service on a site port that another program already serves.

### Fixed

- On macOS, `pm init` and the pm service treated a site port as free when another program held it at a different address, such as 0.0.0.0 beside the service's 127.0.0.1. macOS lets both bind, so the service could take the other program's connections. pm now refuses a port where a server already answers, on macOS as on Linux.
