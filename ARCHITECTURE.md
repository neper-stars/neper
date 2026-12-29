# Neper Architecture

## WebSocket Notifications System

The notification system pushes real-time updates to clients when database resources are modified. Clients receive minimal notifications (resource type, ID, action, timestamp) and can decide whether to refetch.

### Architecture

```
┌─────────────┐     ┌─────────────────┐     ┌─────────────────┐
│   Handler   │────▶│  NATS (internal)│────▶│  All Servers    │
│ (publishes) │     │                 │     │                 │
└─────────────┘     └─────────────────┘     └────────┬────────┘
                                                     │
                                            Each server filters
                                            for its own clients
                                                     │
                                                     ▼
                                            ┌────────────────-─┐
                                            │ WebSocket Client │
                                            │ (only sees what  │
                                            │  they can access)│
                                            └────────────────-─┘
```

NATS is an internal message bus between server components - it's not exposed to clients. Each server instance:

1. Receives all resource change notifications via NATS
2. Filters them per-client based on access control checks
3. Only sends relevant notifications over each user's WebSocket

### Message Format

```json
{
  "type": "session",
  "id": "abc123",
  "action": "updated",
  "timestamp": 1702400000
}
```

**Actions**: `created`, `updated`, `deleted`

**Types**: `session`, `invitation`, `race`, `ruleset`, `session_player_race`

### Access Control

Users only receive notifications for resources they can access:

| Resource Type     | Access Rule                                       |
|-------------------|---------------------------------------------------|
| Session           | User is a member/manager OR session is public     |
| Invitation        | Invitation is addressed to this user              |
| Race              | Race belongs to this user                         |
| Ruleset           | User can access the session that owns the ruleset |
| SessionPlayerRace | User is a member of the session                   |
| TurnFailure       | User is a manager of the session                  |
| FileAccess        | User is a member of the session                   |

Global managers can see all notifications.

### Key Files

- `lib/notify/service.go` - NotifyService that publishes changes to NATS
- `lib/notify/subjects.go` - NATS subject constants
- `restapi/handlers/notifications_responder.go` - WebSocket responder with access filtering
- `restapi/handlers/notifications_get.go` - HTTP handler that upgrades to WebSocket

## Files of all players

During the game, a player who sees the files of the others cheats. Managers may need them to
rescue a game, so they can download them but not secretly: `restapi/handlers/file_access.go`
stores each download in the `file_access` table and sends a `file_access` notification to all
members of the session, before giving the files. This applies to `GET /v1/sessions/{session_id}/files`
and to the complete history of `GET /v1/sessions/{session_id}/backup`. Players read the list at
`GET /v1/sessions/{session_id}/file_accesses`. When the session is archived the game is finished:
everyone can download everything, and nobody is informed. The game cannot continue then:
`checkNotArchived` refuses what could generate a new turn (orders, unblocking, AI control).

New endpoints that give the files of other players must call `commitFileAccess` too.

## Turns as JSON

`GET /v1/sessions/{session_id}/turn/{year}/state` gives what a player knows of the game, for the new
client: no file of the original game is needed. `engine/legacy` of stars-modernclient makes it
(`restapi/handlers/turn_state_get.go`) from the `.m` files of this player for that year **and the years
before**. The original client remembers old reports in a `.h` file, that Neper never receives.
It only uses the player's own files, so there is no `commitFileAccess`.

## Orders as JSON

`PUT /v1/sessions/{session_id}/turn/{year}/orders` takes the orders of the new client
(`restapi/handlers/turn_orders_submit.go`). `legacy.Compile` checks them against the turn of the player and
writes the `.x` file, which is then stored like a submitted one: `TurnSubmitHandler.submit` does the same
checks for both.
Orders can be replaced with `?replace=true` until the last player submits theirs: the turn is then being generated from
them. Without it, a second submission is refused (409), for example the one of another device that knows no orders.

This file has no registration of the original game: `stars-host` accepts it, while `stars.exe` treats such players
as cheaters.

## Who can ask what

- **Address of a client** (`lib/network`): only the reverse proxies of `--trusted-networks` (by default those of private
  networks and of the machine itself) are believed about `X-Forwarded-For`, and the client is the last address there that
  is not trusted. The proxy must add to this header. `RemoteAddr` is then the client everywhere, also in the logs.
- **Limits by address** (`lib/ratelimit`): registrations, and attempts to sign in (`--sign-in-rate-limit`,
  `--sign-in-rate-burst`).
- **`/metrics`**, only there with `--prometheus`, answers the trusted networks alone.
- **Users waiting for an approval** can look around and prepare their account and races. `RestrictPending`
  (`restapi/access_middleware.go`) refuses everything else before the handlers, so a new one cannot forget them.

## Generation of games and turns

`lib/stars.Runner` makes them with **`stars-host`**, a program of the `stars` repository (`lib/stars/host.go`), given by
the option `--stars-host` (`STARS_HOST`) or found in the `PATH`. A turn takes milliseconds. It runs in the directory of
the session, with relative names. Its exit status is 1 for a generated turn, and 0 when it did nothing: the year of the
host file tells the truth. Neper starts without it, but logs an error and cannot make any game.

The Docker image has it in `/usr/local/bin`, with the version and the checksum of `tools/fetch-stars-host.sh`.
`mise run test` fetches the same one for the tests, also in CI.

`stars-host` also reads the order files that players upload, and it is a C program: run Neper in a container, or with a
user that can only write its own directories.

The original `stars.exe` is only there for the players who download it (`/v1/downloads/stars.exe`), Neper never runs it.

## Game client

The package `webclient` serves stars-modernclient at `/play/?session=ID`, from the files that
`mise run fetch-client` puts in `webclient/dist` before a build. They come from the release of the client whose version
is in `go.mod`, checked with `webclient/client.sha256`: change both together. Without them, `/play/` answers 404.

`/play/lobby/` is everything around the turns: account, sessions, races, managing. `/` leads there. Other sites cannot show
it in a frame. A browser cannot send the header `Authorization` with a WebSocket, so for `/v1/notifications` it gives
its token as a protocol: `new WebSocket(url, ["neper", "neper.bearer." + token])`. Pages of other sites are refused, by
comparing the headers `Origin` and `Host`: a reverse proxy must keep `Host`.
These pages are public and hold no data. They get a token from the window that shows them (Astrum),
for each call to the API.

## Deadline of the turns

A manager can limit the time of each turn: `PUT /v1/sessions/{session_id}/deadline`. It is in its own table
(`turn_deadline`), and in the `deadline` of a session for those who read it. The time starts when a turn is generated
(`lib/deadline`), when a manager sets the deadline again, and when orders that block the turn are discarded.

`DeadlineKeeper` (`restapi/handlers/deadline_keeper.go`) looks every 10 seconds for those that have passed:

- with `replace_missing`, the players without orders become AIs, of the kind of their race when the original has one, and
  the turn is generated. When nobody submitted orders, nobody is replaced and the turn waits for a manager.
- without it, the turn waits: `missed` is true until a manager replaces the missing players or gives more time, or they
  submit their orders.

Everything that changes orders or who plays takes the lock of the last files of the session
(`lockLastSessionFilesQuery`): otherwise the last orders and a replacement, at the same time, would not see each other
and nobody would ask for the turn.

## Orders that block a turn

`stars-host` does not generate the turn when it refuses the orders of a player. Nobody gets
the next turn then. Neper has three protections:

1. **Sanity checks** (`lib/stars/sanitycheck.go`): orders are refused with a 400 error when they
   are submitted if they are known to block it. New checks go in the `sanityChecks` list, or in
   `orders.Check` of houston when they are about the content of the file.
2. **Diagnosis** (`lib/stars/diagnosis.go`): when the turn is refused (`TurnRefusedError`) or takes too
   long, Neper tries again in a temporary directory, without any orders and then with the
   orders of each player alone. The report tells which players are blocking or passing, with the
   message of `stars-host` for each failure. It is stored in the `turn_failure` table,
   managers get a `turn_failure` notification and read it at
   `GET /v1/sessions/{session_id}/turn/{year}/failure`.
3. **Unblocking** (`restapi/handlers/turn_unblock.go`): with
   `POST /v1/sessions/{session_id}/turn/{year}/unblock`, a manager discards the orders of the
   blocking players, who can then submit new ones. The turn is generated when everyone has
   submitted. Without any player in the request, Neper tries again with the same orders. This
   removes the failure, and managers get a `turn_failure` notification with the action `deleted`.
