#!/usr/bin/env node
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { spawn } = require("node:child_process");

const platform = process.platform;
const arch = process.arch;
const exe = platform === "win32" ? "nowdiff.exe" : "nowdiff";

// The matching platform package is installed through optionalDependencies.
// Scoped packages are preferred; unscoped names are a fallback for registries
// where the scope is unavailable.
function resolveBinary() {
  const candidates = [
    `@nowdiff/${platform}-${arch}`,
    `nowdiff-${platform}-${arch}`,
  ];
  for (const name of candidates) {
    try {
      const manifest = require.resolve(`${name}/package.json`);
      const bin = path.join(path.dirname(manifest), "bin", exe);
      if (fs.existsSync(bin)) {
        return bin;
      }
    } catch (_) {
      // Try the next candidate.
    }
  }
  return null;
}

const bin = resolveBinary();
if (!bin) {
  console.error(
    `nowdiff: no prebuilt binary found for ${platform}/${arch}.\n` +
      `Expected @nowdiff/${platform}-${arch} or nowdiff-${platform}-${arch}.\n` +
      `Reinstall the package, or build from source:\n` +
      `  go install github.com/yakupseymen/nowdiff/cmd/nowdiff@latest`
  );
  process.exit(1);
}

const child = spawn(bin, process.argv.slice(2), { stdio: "inherit" });
child.on("error", (err) => {
  console.error(`nowdiff: failed to start binary: ${err.message}`);
  process.exit(1);
});
child.on("exit", (code, signal) => {
  if (signal) {
    process.kill(process.pid, signal);
    return;
  }
  process.exit(code === null ? 1 : code);
});
