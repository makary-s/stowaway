# Claude Code

Add these entries to the existing hooks in your user settings, preserving other
handlers. Replace both paths with absolute paths to trusted installed files.
Quote each path if it contains spaces.

```json
{
  "hooks": {
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "/opt/stowaway/integrations/agents/notify /usr/local/bin/stowaway"}]}
    ],
    "UserPromptSubmit": [
      {"hooks": [{"type": "command", "command": "/opt/stowaway/integrations/agents/notify /usr/local/bin/stowaway"}]}
    ]
  }
}
```

Remove just these two entries to disable the checks. The Python 3 handler
uses the event's working directory and runs `stowaway event notify --json`.
It never syncs files. It supplies a fixed instruction for conflicts or pending
updates. To check manually, run `stowaway status` and inspect `stowaway diff`
privately. A diff may contain credentials.
