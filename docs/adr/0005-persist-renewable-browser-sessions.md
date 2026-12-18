# Persist renewable browser sessions

Use SCS with its pgxstore for browser sessions and OAuth challenges. The browser
holds an opaque token while PostgreSQL stores the session with an absolute
lifetime and sliding idle deadline. Renew the deadline on authenticated workspace
requests so users can work across replicas and restarts. A guarded renewal update
prevents an in-flight renewal from restoring a signed-out browser's access.

The initial policy counts automatic workspace requests as activity because the
workspace still polls for updates. An absolute eight-hour limit requires a new
GitHub team membership check even while requests continue. The session status
endpoint is read-only so expiry checks cannot keep a session alive.

Use Joinery Auth's cookie adapter in Ember for session state, authenticated
requests, and cross-tab sign-out. The server exposes the adapter's user and
logout contract and owns GitHub authorization and browser session persistence.
