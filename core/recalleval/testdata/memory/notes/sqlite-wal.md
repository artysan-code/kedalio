# SQLite write-ahead log

In WAL mode readers do not block the writer and the writer does not block readers. The log is a second file next to the
database; a checkpoint copies it back. Good fit for one device with one process writing.
