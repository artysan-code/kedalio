# Postgres versus SQLite

For a tool with one user and one machine, SQLite is simpler: no server, one file to back up. Postgres earns its place
when several services write at once or when the data must be reachable over the network.
