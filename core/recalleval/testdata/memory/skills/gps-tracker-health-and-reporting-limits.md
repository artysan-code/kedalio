# GPS tracker health and reporting limits

Know-how about the van trackers, whatever the van: what the status light says, how long a tracker needs to recover, and what
the vendor limits.

## Status light

- Green: the tracker reports every 30 seconds.
- Amber: it has a position but no network; it keeps the last hours and sends them when the network is back.
- Red: it has lost the SIM registration. Reboot it once (ignition off for two minutes), then wait up to 45 minutes before
  anything else; a red light that stays beyond that means the SIM needs the carrier, not the tracker.

## Errors and identifiers

- Error 5521 means the SIM ID the tracker presents is not the one registered: use the ID printed on the tracker, never the
  carrier account number.
- A tracker may send at most 2000 positions a day; past that the vendor throttles it until midnight UTC.
