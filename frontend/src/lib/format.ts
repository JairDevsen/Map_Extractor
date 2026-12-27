const int = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 0 });
const dec = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 1 });
const dateTime = new Intl.DateTimeFormat("pt-BR", { dateStyle: "short", timeStyle: "short" });
const date = new Intl.DateTimeFormat("pt-BR", { dateStyle: "short" });

export const number = (n: number) => int.format(n);
export const decimal = (n: number) => dec.format(n);
export const percent = (part: number, total: number) => (total > 0 ? `${int.format((100 * part) / total)}%` : "0%");
export const when = (ms: number) => (ms ? dateTime.format(ms) : "");
export const day = (ms: number) => (ms ? date.format(ms) : "");
export const plural = (n: number, one: string, many: string) => `${int.format(n)} ${n === 1 ? one : many}`;

/** 45 s, 12 min 5 s, 3 h 20 min */
export function duration(ms: number): string {
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} min ${s % 60} s`;
  return `${Math.floor(m / 60)} h ${m % 60} min`;
}

/** Tempo estimado, arredondado: não sugere precisão que não existe. */
export function minutes(min: number): string {
  if (min < 60) return `${int.format(Math.max(1, min))} min`;
  const h = min / 60;
  return h < 48 ? `${dec.format(h)} h` : `${int.format(h / 24)} dias`;
}

/** Aceita "12,5" ou "12.5". */
export function parseDecimal(text: string): number {
  return Number(text.trim().replace(",", "."));
}

export const hostOf = (url: string) => {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return url;
  }
};

export const instaUser = (url: string) => url.replace(/^https?:\/\/(www\.)?instagram\.com\//, "@").replace(/\/$/, "");
