"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

// Run against the local VS Code installation and an isolated user profile.
const extension = path.resolve(__dirname, "..");
const repo = path.resolve(extension, "../..");
const scratch = path.join(repo, ".tmp", "vscode-test");
fs.mkdirSync(scratch, { recursive: true });
const profile = fs.mkdtempSync(path.join(scratch, "profile-"));
// VS Code creates a Unix socket under user-data-dir. A deeply nested
// worktree can exceed the socket path limit before the host even starts.
const data = fs.mkdtempSync(path.join(os.tmpdir(), "mf-"));
const build = spawnSync("go", ["build", "-o", profile + path.sep, "."], { cwd: repo, stdio: "inherit" });
if (build.error) throw build.error;
if (build.status !== 0) process.exit(1);
const workspace = path.join(profile, "workspace");
fs.mkdirSync(workspace);
fs.writeFileSync(path.join(workspace, "album.proto"), "package app; message Album {}");
fs.writeFileSync(path.join(workspace, "types.memefish"), "CREATE PROTO BUNDLE (app.Album)");
fs.writeFileSync(path.join(workspace, "schema.sql"), "CREATE TABLE Albums (Id INT64) PRIMARY KEY(Id)");
fs.writeFileSync(path.join(workspace, "query.memefish"), "SELECT a.Id FROM Albums AS a");
const result = spawnSync("code", [
    "--new-window", "--wait", "--disable-extensions", "--disable-workspace-trust",
    "--user-data-dir", data,
    "--extensions-dir", path.join(profile, "extensions"),
    "--extensionDevelopmentPath", extension,
    "--extensionTestsPath", path.join(__dirname, "smoke.js"),
    workspace,
], {
    stdio: "inherit",
    env: { ...process.env, PATH: profile + path.delimiter + process.env.PATH },
    timeout: 90000,
});
if (result.error) throw result.error;
if (result.status !== 0) process.exit(result.status ?? 1);
// The code CLI can return success even when the extension host test failed.
const receipt = path.join(profile, "passed");
if (!fs.existsSync(receipt)) throw new Error(`Extension test did not pass. See ${data}/logs`);
console.log("Memefish extension smoke test passed");
