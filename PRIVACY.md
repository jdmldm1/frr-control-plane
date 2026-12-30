# Privacy

The FRR Control Plane agent runs next to FRRouting on your own router and serves a dashboard for that
node. It has no account, telemetry, analytics or advertising, and sends nothing to the developer.

## What it stores

The agent keeps a history of routes, links, incidents and running-config snapshots in a local SQLite
database so the dashboard can replay and compare past states. Running configs can contain passwords
or keys set in FRR, so protect the agent's data directory like the FRR config itself.

## What crosses the network

- **Dashboard** on port 8080. Without `-auth-token` (`AUTH_TOKEN`), anyone who can reach the port can
  read it; set a token, and optionally a read-only `-read-token`, on networks you do not fully trust.
- **Alerts** (optional, off unless configured): incident details go to the destinations you set, such
  as a Slack, Teams or Mattermost webhook, PagerDuty, or an SMTP server. Each handles that data under
  its own privacy policy.

Nothing else is sent to third parties.
