import * as path from "path";
import * as vscode from "vscode";
import {
  LanguageClient,
  LanguageClientOptions,
  ServerOptions,
  TransportKind,
} from "vscode-languageclient/node";

let client: LanguageClient;

export function activate(context: vscode.ExtensionContext) {
  // Point this at your built binary
  const serverPath = "/home/grizak/Documents/coding/Wick/dist/wick";
  // Or, to always use the repo build: path.join(context.extensionPath, "../../dist/wick")

  const serverOptions: ServerOptions = {
    run: { command: serverPath, args: ["lsp"], transport: TransportKind.stdio },
    debug: {
      command: serverPath,
      args: ["lsp"],
      transport: TransportKind.stdio,
    },
  };

  const clientOptions: LanguageClientOptions = {
    documentSelector: [{ scheme: "file", language: "wick" }],
    synchronize: {
      fileEvents: vscode.workspace.createFileSystemWatcher("**/.wk"),
    },
  };

  client = new LanguageClient(
    "wick",
    "Wick Language Server",
    serverOptions,
    clientOptions,
  );
  client.start();
}

export function deactivate(): Thenable<void> | undefined {
  return client?.stop();
}
