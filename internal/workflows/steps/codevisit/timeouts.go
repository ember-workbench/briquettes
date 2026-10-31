package codevisit

import "time"

// HeartbeatTimeout bounds missing heartbeats during a native agent invocation.
const HeartbeatTimeout = time.Minute
