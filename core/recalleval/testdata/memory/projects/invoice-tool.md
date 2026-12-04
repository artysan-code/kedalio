# Invoice Tool

A small command-line tool that turns a month of time entries into a PDF invoice. Written in Go, stores everything in a
single SQLite file. Dave wrote the CSV export; Alice owns the layout.

## Relations

- built_by [[people/dave-okafor]]
- uses [[notes/invoice-template]]
- stores_data_in [[notes/sqlite-wal]]

## Status

- Version 0.4 handles multiple currencies. Next: reminders for unpaid invoices.
