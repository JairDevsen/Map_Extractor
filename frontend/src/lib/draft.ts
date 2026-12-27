import type { config, domain } from "./api";

/** Pesquisa em edição. É salva localmente para não se perder ao trocar de tela. */
export type Draft = domain.ExtractionConfig;

export const emptyDraft = (s: config.Settings): Draft => ({
  name: "",
  regions: [],
  niches: [],
  excludeKeywords: [],
  criteria: { phone: "", website: "", instagram: "", address: "" },
  density: s.defaultDensity,
  maxPerSearch: s.defaultMaxPerQuery,
  searchWebsites: true,
  autoValidate: false,
  minFollowers: s.minFollowers,
});

/** Listas vazias chegam do Go como null em configurações antigas. */
export const fromConfig = (c: domain.ExtractionConfig): Draft => ({
  ...c,
  name: "",
  regions: c.regions ?? [],
  niches: (c.niches ?? []).map((n) => ({ ...n, keywords: n.keywords ?? [] })),
  excludeKeywords: c.excludeKeywords ?? [],
});

export const MIN_RADIUS = 0.5;
export const MAX_RADIUS = 100;

/** O controle deslizante é logarítmico: dá precisão nos raios pequenos, onde
 *  um quilômetro faz diferença, sem perder o alcance de 100 km. */
export const radiusToSlider = (km: number) => (1000 * Math.log(km / MIN_RADIUS)) / Math.log(MAX_RADIUS / MIN_RADIUS);

export function sliderToRadius(v: number): number {
  const km = MIN_RADIUS * Math.pow(MAX_RADIUS / MIN_RADIUS, v / 1000);
  const step = km < 10 ? 0.5 : km < 30 ? 1 : 5;
  return clampRadius(Math.round(km / step) * step);
}

export const clampRadius = (km: number) => Math.min(MAX_RADIUS, Math.max(MIN_RADIUS, km));
