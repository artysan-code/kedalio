# Your due tasks in a calendar app

The core can serve your open tasks that have a due day as a calendar feed (iCalendar, `.ics`), so Google Calendar, Apple
Calendar, Thunderbird or any app that subscribes to a URL shows them. The feed is read-only and is managed from the
command line only.

## Subscribe

The core must be reachable at a public address (`-public-url`). Make a calendar token:

```sh
docker exec <container> kedalio-core tokens create phone -policy calendar -public-url https://core.example.com
```

`create` prints the feed URL once, `https://core.example.com/calendar/kdl_<secret>.ics`; only the token's hash is kept,
so a lost URL is replaced by a new token with a new name. Paste the URL into the app's "subscribe to a calendar by URL".
The URL is the secret: anyone who has it can read the feed.

`-detail` says how much a calendar entry tells:

- `private` (default): every entry is titled "Task due" with its day (and time, when the task has one). Nothing else.
- `titles`: the entry carries the task's title.

Never in the feed, whatever the detail: notes, people, projects, links, labels.

## What is in it

Open tasks (todo, doing, waiting) that are the owner's own, with a due day (a task for, assigned to or waiting on
someone else is left out, the same rule as the app's "others" view), from 14 days ago to 365 days ahead. A task with a time is an
event at that time in the owner's time zone; one without is an all-day event.

## Stop it

```sh
docker exec <container> kedalio-core tokens list
docker exec <container> kedalio-core tokens revoke phone
```

A revoked, an unknown and a non-calendar token all get the same 404. A calendar token opens nothing else: `/mcp` refuses
it. A normal `kdl_` token (the cloud policy) does not open the feed either.

## Good to know

- The calendar app, and the provider behind it, fetch the URL from their servers and keep a copy of what it says. See
  [SECURITY.md](../SECURITY.md#calendar-feeds).
- Apps refresh when they like (Google Calendar can take hours); the core answers with `Cache-Control: max-age=900` and an
  `ETag`, and a request with `If-None-Match` gets 304 when nothing changed.
- Requests are limited per address.
