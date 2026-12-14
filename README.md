# Wake Bot

A private Telegram bot that helps you return to an **08:00 wake, 12:00 lunch, 18:00 dinner** schedule. It shifts meals by half of the wake delay (rounded down to minutes) and moves the next wake 30 minutes earlier, never earlier than 08:00.

## Run locally

Install Go 1.25+ and [Task](https://taskfile.dev/), then:

```sh
test -e .env || cp .env.example .env
chmod 600 .env
# Fill in TG_TOKEN, ALLOWED_USERS, and your time zone in .env.
task dev  # or: task d
```

- `TG_TOKEN`: token from BotFather. Use a separate bot token for local development; two processes cannot poll on the same token.
- `ALLOWED_USERS`: numeric Telegram **user IDs** (e.g. `123456789,987654321`). The bot only handles private chats from the allowlist.
- `TIME_ZONE`: IANA zone for all users, such as `Europe/Berlin` (default: `UTC`).
- `TG_PROXY`: Telegram proxy URL, for example `http://127.0.0.1:12334` for the local sing-box listener. If omitted, Go uses its standard `HTTPS_PROXY`/`NO_PROXY` environment settings.
- `WAKE_DB_PATH`: SQLite file (default: `data/wake-bot.db`).

Exported environment variables override `.env`. Use literal `KEY=VALUE` lines, without `export`, quotes, or variable interpolation. Run `task test` for the Go tests; no Telegram token is needed for tests.

## Telegram commands

| Command or button | What it does |
| --- | --- |
| `/test 12:00` | Previews lunch at 14:00, dinner at 20:00, and tomorrow’s wake at 11:30, without scheduling anything. |
| `/wake` | Logs the current local time. |
| `/wake 12:00` | Logs today’s actual wake time. Like `/wake`, it replaces all previous reminders, including snoozed ones, with reminders for today’s remaining meals and tomorrow’s wake. |
| `/reset` | Clears all your reminders, including snoozes and a wake reminder scheduled yesterday. It doesn’t create a new schedule. |
| **Delay 30 min** | Snoozes only that meal reminder, for 30 minutes from the tap. |
| **Woke on time** | Uses the scheduled wake time, not the tap time, to schedule that day’s meals and tomorrow’s wake. If you woke at a different time, use `/wake HH:MM`. |

If yesterday’s plan says to wake at 11:17 but you woke at 08:00, send `/wake 08:00`. It cancels the 11:17 reminder and schedules the remaining meals and tomorrow’s wake from your actual wake time. No `/reset` needed first.

Live mode skips meals that are already past or would fall outside the wake date. The bot doesn’t advance the plan if you ignore a wake reminder. Pending reminders survive restarts and expire at local midnight on the day they’re due. Telegram and device settings control whether reminders make a sound.

## Deploy to `remote_workstation`

[GitHub Actions](.github/workflows/ci.yml) tests pull requests. After tests pass on `main`, it builds a Linux amd64 image and runs [Ansible](deploy/deploy.yaml) against the `remote_workstation` inventory alias. The playbook transfers the image directly (no registry credentials), runs Docker Compose from `/srv/deploy/wake-bot`, and preserves `data/wake-bot.db` there.

Create the GitHub **`production`** environment and configure:

| Kind | Name | Value |
| --- | --- | --- |
| Secret | `WORKSTATION_HOST` | SSH hostname or IP reachable from the GitHub runner |
| Secret | `WORKSTATION_USER` | SSH deployment user |
| Secret | `WORKSTATION_PORT` | SSH port, if not `22` |
| Variable | `TIME_ZONE` | IANA zone, if not `UTC` |
| Secret | `WORKSTATION_SSH_KEY` | Private key for unattended SSH |
| Secret | `WORKSTATION_KNOWN_HOSTS` | Verified SSH host key entry, using `[host]:port` for a nonstandard port |
| Secret | `TG_TOKEN` | Production Telegram bot token |
| Secret | `ALLOWED_USERS` | Comma-separated numeric Telegram user IDs |

The workstation needs Docker Compose v2 and the existing sing-box proxy on port `20171`. Compose routes Telegram through `host.docker.internal:20171`. The CI SSH user needs Docker access but does not need a sudo password in GitHub. Restrict the production environment to trusted branches and use a dedicated deployment key, not a personal key.

Before the first deployment, create the private deployment and data directories using the neighboring admin inventory:

```sh
ansible-playbook -i ../ansible-playbooks/hosts \
  --vault-password-file ../ansible-playbooks/.ansible_pass deploy/deploy.yaml --tags bootstrap
```

To deploy manually, export `TG_TOKEN`, `ALLOWED_USERS`, and optionally `TIME_ZONE`, then run:

```sh
docker build --platform linux/amd64 -t wake-bot:production .
export WAKE_IMAGE_ARCHIVE="$(mktemp)"
docker save -o "$WAKE_IMAGE_ARCHIVE" wake-bot:production
ansible-playbook -i ../ansible-playbooks/hosts \
  --vault-password-file ../ansible-playbooks/.ansible_pass deploy/deploy.yaml
rm -f "$WAKE_IMAGE_ARCHIVE"
```
