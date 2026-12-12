"use strict";

const assert = require("node:assert/strict");
const vscode = require("vscode");

async function eventually(check) {
    const deadline = Date.now() + 20000;
    do {
        if (await check()) return;
        await new Promise(resolve => setTimeout(resolve, 200));
    } while (Date.now() < deadline);
    assert.fail(`Timed out waiting for ${check.name}`);
}

exports.run = async () => {
    const root = vscode.workspace.workspaceFolders[0].uri;
    const uri = vscode.Uri.joinPath(root, "query.memefish");
    const doc = await vscode.workspace.openTextDocument(uri);
    assert.equal(doc.languageId, "memefish");
    await vscode.window.showTextDocument(doc);
    await eventually(async function columnHover() {
        const hovers = await vscode.commands.executeCommand("vscode.executeHoverProvider", uri, new vscode.Position(0, 9));
        return hovers.some(hover => hover.contents.some(item => item.value?.includes("Id INT64")));
    });
    await vscode.workspace.fs.writeFile(vscode.Uri.joinPath(root, "schema.sql"),
        Buffer.from("CREATE TABLE Albums (Id STRING(MAX)) PRIMARY KEY(Id)"));
    await eventually(async function updatedColumnHover() {
        const hovers = await vscode.commands.executeCommand("vscode.executeHoverProvider", uri, new vscode.Position(0, 9));
        return hovers.some(hover => hover.contents.some(item => item.value?.includes("Id STRING(MAX)")));
    });
    const edit = new vscode.WorkspaceEdit();
    edit.replace(uri, new vscode.Range(0, 9, 0, 11), "Missing");
    assert.ok(await vscode.workspace.applyEdit(edit));
    await eventually(function missingColumn() {
        return vscode.languages.getDiagnostics(uri).some(diagnostic => diagnostic.message.includes("Missing"));
    });
    assert.equal(vscode.languages.getDiagnostics(uri).filter(diagnostic => diagnostic.message.includes("Missing")).length, 1);
    const types = await vscode.workspace.openTextDocument(vscode.Uri.joinPath(root, "types.memefish"));
    await vscode.window.showTextDocument(types);
    await eventually(async function protoLink() {
        const links = await vscode.commands.executeCommand("vscode.executeLinkProvider", types.uri);
        return links.some(link => link.target?.toString() === vscode.Uri.joinPath(root, "album.proto").toString()
            && types.getText(link.range) === "app.Album");
    });
    await vscode.workspace.fs.writeFile(vscode.Uri.joinPath(root, "..", "passed"), Buffer.from("ok"));
};
