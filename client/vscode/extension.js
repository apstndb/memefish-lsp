"use strict";
const vscode = require("vscode");
const { LanguageClient } = require("vscode-languageclient/node");

let client;

async function activate(context) {
    const command = vscode.workspace.getConfiguration("memefish").get("serverPath", "").trim() || "memefish-lsp";
    const watcher = vscode.workspace.createFileSystemWatcher("**/*.{sql,memefish,proto}");
    const diagnostics = vscode.languages.createDiagnosticCollection("memefish");
    context.subscriptions.push(watcher, diagnostics);
    client = new LanguageClient("memefish", "Memefish", { command }, {
        documentSelector: [{ scheme: "file", language: "memefish" }],
        synchronize: { fileEvents: watcher },
        // Push and pull diagnostics describe the same documents. The extension
        // owns the shared collection for the lifetime of both registrations.
        diagnosticCollectionProvider: {
            create: () => diagnostics,
            dispose: () => diagnostics.clear(),
        },
    });
    try {
        await client.start();
    } catch (error) {
        await deactivate();
        throw new Error(`Could not start Memefish. Check memefish.serverPath or PATH: ${error.message}`);
    }
}

async function deactivate() {
    const current = client;
    client = undefined;
    await current?.dispose();
}

module.exports = { activate, deactivate }
