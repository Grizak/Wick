import * as fs from "fs";
import * as path from "path";
import * as vscode from "vscode";
import {
  LanguageClient,
  LanguageClientOptions,
  ServerOptions,
  TransportKind,
} from "vscode-languageclient/node";

let client: LanguageClient;

function findOnPath(name: string): string | undefined {
  const extensions =
    process.platform === "win32"
      ? (process.env.PATHEXT ?? ".EXE;.CMD;.BAT").split(";")
      : [""];

  for (const dir of (process.env.PATH ?? "").split(path.delimiter)) {
    if (!dir) continue;

    for (const ext of extensions) {
      const candidate = path.join(dir, name + ext);
      try {
        fs.accessSync(
          candidate,
          process.platform === "win32" ? fs.constants.F_OK : fs.constants.X_OK,
        );
        return candidate;
      } catch {
        // Try the next PATH entry or extension.
      }
    }
  }

  return undefined;
}

export function activate(context: vscode.ExtensionContext) {
  const serverPath = findOnPath("wick");

  if (!serverPath) {
    void vscode.window.showErrorMessage(
      "Wick Language Server was not found on PATH. Install it or add its directory to PATH, then restart VS Code.",
    );
    return;
  }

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
      fileEvents: vscode.workspace.createFileSystemWatcher("**/*.wk"),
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
