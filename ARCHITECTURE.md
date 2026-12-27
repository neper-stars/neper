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

## Game client

The package `webclient` serves stars-modernclient at `/play/?session=ID`, from the files that
`mise run fetch-client` copies in `webclient/dist` before a build. Without them, `/play/` answers 404.
These pages are public and hold no data. They get a token from the window that shows them (Astrum),
for each call to the API.

## Orders that block a turn

stars! shows an error window and waits for a click when it refuses some orders. Nobody gets
the next turn then. Neper has three protections:

1. **Sanity checks** (`lib/stars/sanitycheck.go`): orders are refused with a 400 error when they
   are submitted if they are known to block stars!. New checks go in the `sanityChecks` list, or in
   `orders.Check` of houston when they are about the content of the file.
2. **Diagnosis** (`lib/stars/diagnosis.go`): when stars! does not finish before the timeout, Neper
   takes a screenshot and tries again in a temporary directory, without any orders and then with the
   orders of each player alone. The report tells which players are blocking or passing, with the
   message and a screenshot of stars! for each failure. It is stored in the `turn_failure` table,
   managers get a `turn_failure` notification and read it at
   `GET /v1/sessions/{session_id}/turn/{year}/failure`.
3. **Unblocking** (`restapi/handlers/turn_unblock.go`): with
   `POST /v1/sessions/{session_id}/turn/{year}/unblock`, a manager discards the orders of the
   blocking players, who can then submit new ones. The turn is generated when everyone has
   submitted. Without any player in the request, stars! tries again with the same orders. This
   removes the failure, and managers get a `turn_failure` notification with the action `deleted`.

The diagnosis takes as long as the timeout for each blocking player. Other turns wait meanwhile.
