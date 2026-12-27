import { Markdown, openSessionLink } from "@koe/sessions";
import { useApp } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { memo, startTransition, useEffect, useState } from "react";
import { terminalEnvironmentOf } from "../terminals/terminalEnvironment";
import type { OpenFile } from "./FilesModel";

export const MarkdownPreview = memo(function MarkdownPreview({ file, session, read }: {
  file: OpenFile;
  session: SessionRef;
  read: (file: OpenFile) => Promise<string | undefined>;
}) {
  const { client } = useApp();
  const [text, setText] = useState("");
  useEffect(() => {
    let current = true;
    // A clean file can have a newer engine revision still on its way to Monaco.
    const source = file.dirty ? read(file) : Promise.resolve(file.view.kind === "text" ? file.view.saved : "");
    void source.then((value) => {
      if (current) startTransition(() => setText(value ?? ""));
    });
    return () => { current = false; };
  }, [file, read]);

  return (
    <div style={{ position: "absolute", inset: 0, overflow: "auto", padding: 16, overflowWrap: "anywhere" }}>
      <Markdown text={text} openLink={(url) => {
        void openSessionLink(client, {
          engineId: session.engineId, session, url, browser: (link) => terminalEnvironmentOf(client).system.open(link),
        }).catch(() => {});
      }} />
    </div>
  );
});
