# SupaBird plugin for Mattermost

Schedule social media posts, see and cancel them, and get post ideas from SupaBird, with one slash command: `/supabird`.

**Requires a SupaBird account. SupaBird is a paid service with a free trial.** The plugin is free; the SupaBird account behind it is not. Start the free trial at [supabird.io](https://supabird.io). After the trial SupaBird needs a paid plan.

SupaBird is a social media growth agent. It supports all major social media platforms.

## Commands

| Command | What it does |
| --- | --- |
| `/supabird schedule <text>` | Schedules a post in your next free posting slot |
| `/supabird schedule <text> at 2026-12-24T10:00Z` | Schedules it at that time (ISO 8601; no offset means UTC; a date alone means 09:00 UTC) |
| `/supabird scheduled` | Lists your next 10 scheduled posts with their ids |
| `/supabird unschedule <id>` | Cancels a scheduled post (it moves to Drafts in SupaBird) |
| `/supabird ideas <topic>` | Asks SupaBird for post ideas. SupaBird works on it in the background; if the ideas are not ready after a few seconds, run `/supabird ideas` again a minute later to get them |
| `/supabird connect <sb_live_key>` | Saves your own SupaBird API key, for you only |
| `/supabird disconnect` | Removes your saved key |
| `/supabird status` | Tests the connection and shows the account, plan and number of social sets |
| `/supabird sets` / `/supabird set <name or id>` | Lists your social sets / picks the one to use |
| `/supabird help` | Shows this list |

Every answer is ephemeral: only you see it. Posts are always scheduled: the plugin never posts right now. A post with no `at` goes to your next free slot (SupaBird picks it within the next 8 days); it goes to the networks SupaBird has switched on for new posts (X only for an account without social sets), the same as a post made through SupaBird's API without a network list.

## Install

1. Download `com.supabird.mattermost-plugin-<version>.tar.gz` from the [latest release](https://github.com/Farid18baku/mattermost-plugin-supabird/releases/latest).
2. In Mattermost: System Console, Plugins, Plugin Management, *Upload Plugin*, then *Enable*. (Plugin uploads must be allowed: `PluginSettings.EnableUploads`.)
3. Needs Mattermost server 11.7.0 or newer.

## Set up

1. Make an API key in SupaBird: Profile, then *API & apps*. It starts with `sb_live_`.
2. Either each person runs `/supabird connect <key>` with their own key, or an admin pastes one key into *Workspace SupaBird API key* in the plugin's System Console settings. **For v1 a workspace key is shared:** everyone without a key of their own then schedules to that one SupaBird account, so only set it for a workspace that shares one SupaBird account.
3. Run `/supabird status`. If the account has several social sets, run `/supabird sets` and then `/supabird set <name or id>` (or an admin fills in *Workspace social set*).

## Errors you may see

- **SupaBird Pro or trial needed:** every SupaBird API call needs an account with a trial or a plan.
- **Try again in N seconds:** SupaBird limits requests (60 a minute, 20 writes a minute); the plugin tells you the wait from SupaBird's `Retry-After`.
- **Several social sets:** pick one with `/supabird set`.

## What is sent to SupaBird, and when

The plugin talks only to SupaBird's API at **api.supabird.io**, and only when someone runs a `/supabird` command. It sends the API key (as `Authorization: Bearer`), and for `schedule` the post text, the time and the social set; for `ideas` the topic; for `unschedule` the post id. It reads nothing else from Mattermost except who ran the command, to answer that person. No analytics, no telemetry, no ads.

- Privacy policy: <https://supabird.io/privacy>
- Terms: <https://supabird.io/terms>

**Where keys are stored:** personal keys are saved in the plugin's key-value store, encrypted with AES-GCM using the *Encryption key* setting, or, when that is empty, a random key the plugin makes once and keeps next to them in the same store (this keeps the keys out of casual reading, not out of reach of someone with full database access; regenerating the setting makes everyone run `/supabird connect` again). The workspace key is a secret plugin setting. Revoke a key at any time in SupaBird under Profile, then *API & apps*. Mattermost may keep a typed slash command in its own logs, so treat a key typed in `/supabird connect <key>` as exposed to your server's administrators and revoke it if that matters to you.

## Status

The command code has unit tests (`make test`, with a fake SupaBird server) and passes `make check-style` (golangci-lint). Its requests were checked live against the real SupaBird API (schedule a week out, list, unschedule). The plugin was installed in a real Mattermost server (12.1.1 with PostgreSQL, in containers) and every `/supabird` subcommand was run through the slash-command API with a real SupaBird key (output in `server-test/e2e-output.txt`). That run found a bug in 1.0.0 (personal keys could not be saved until an admin had saved the plugin settings); 1.0.1 fixes it. It was not tried on other Mattermost versions or through the web or mobile apps. Please report problems as [issues](https://github.com/Farid18baku/mattermost-plugin-supabird/issues) on this repository or to farid@supabird.io.

## Development

Built from [mattermost-plugin-starter-template](https://github.com/mattermost/mattermost-plugin-starter-template) (server side only). The Makefile does not run in a folder path that contains spaces.

```
make test         # unit tests
make check-style  # go vet + golangci-lint
make dist         # dist/com.supabird.mattermost-plugin-<version>.tar.gz (all platforms)
SUPABIRD_TEST_API_KEY=sb_live_... go test ./server/supabird -run TestLive -v   # live check: schedules one post 9 days out, then unschedules it
```

Licence: Apache 2.0 (as the starter template). Support: farid@supabird.io · Website: <https://supabird.io>
