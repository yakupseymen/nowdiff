# Security Policy

## Supported versions

The latest 0.x release receives security fixes. Older releases are not
maintained.

## Reporting a vulnerability

Please do not open a public issue for security problems.

Use GitHub's private vulnerability reporting:

1. Open the **Security** tab of this repository.
2. Click **Report a vulnerability**.
3. Include the affected version, a minimal reproduction, and the impact.

You can expect an initial response within a few days. Once a fix is ready, a
patched release is published and the advisory is disclosed with credit unless
you prefer to stay anonymous.

## Scope

`nowdiff` is a local terminal tool. It does not include telemetry, does not
make network requests at runtime, and does not send file contents anywhere.
The security-relevant surface is therefore local: untrusted file names and
file contents rendered to the terminal, the git commands it invokes, and the
release pipeline.

Reports about the following are especially useful:

- terminal escape or control-character injection through paths, file names,
  file contents, or git metadata;
- path traversal or symlink handling in the snapshot watcher;
- command injection through release tags or workflow inputs;
- supply-chain issues in the published binaries or npm packages.
