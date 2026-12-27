import * as App from "../../wailsjs/go/app/App";

export * as api from "../../wailsjs/go/app/App";
export type * from "../../wailsjs/go/models";

/** O backend devolve erros em português; aqui só se ajusta a apresentação. */
export function errorText(e: unknown): string {
  const text = (e instanceof Error ? e.message : String(e)).trim() || "Falha inesperada";
  return text
    .split("\n")
    .map((l) => l.charAt(0).toUpperCase() + l.slice(1))
    .join(". ");
}

export const openLink = (url: string) => App.OpenURL(url);
