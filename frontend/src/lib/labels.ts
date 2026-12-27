import type { domain } from "../../wailsjs/go/models";

export const leadStatus: Record<string, string> = {
  novo: "Novo",
  qualificado: "Qualificado",
  contatado: "Contatado",
  negociacao: "Em negociação",
  cliente: "Cliente",
  perdido: "Perdido",
};

export type Tone = "good" | "bad" | "warn" | "info" | "quiet";

export const runStatus: Record<string, { label: string; tone: Tone }> = {
  pendente: { label: "Na fila", tone: "quiet" },
  executando: { label: "Em andamento", tone: "info" },
  pausada: { label: "Pausada", tone: "warn" },
  concluida: { label: "Concluída", tone: "good" },
  cancelada: { label: "Cancelada", tone: "quiet" },
  erro: { label: "Com erro", tone: "bad" },
};

export const instaStatus: Record<string, { label: string; tone: Tone }> = {
  "": { label: "Pendente", tone: "quiet" },
  aprovado: { label: "Aprovado", tone: "good" },
  rejeitado: { label: "Rejeitado", tone: "warn" },
  indisponivel: { label: "Indisponível", tone: "quiet" },
};

export const density: Record<string, { label: string; hint: string }> = {
  economica: { label: "Econômica", hint: "Uma busca a cada 8 km. Rápida, indicada para nichos raros ou regiões amplas." },
  equilibrada: { label: "Equilibrada", hint: "Uma busca a cada 4 km. Bom equilíbrio entre tempo e cobertura." },
  detalhada: { label: "Detalhada", hint: "Uma busca a cada 2 km. Encontra mais empresas em centros densos e leva mais tempo." },
};

export const emptyFilter: domain.LeadFilter = {
  search: "",
  ids: [],
  extractionId: 0,
  validationId: 0,
  niches: [],
  cities: [],
  regions: [],
  statuses: [],
  tags: [],
  phone: "",
  website: "",
  instagram: "",
  address: "",
  minFollowers: 0,
  maxFollowers: 0,
  instaStatus: "",
  approval: "",
  duplicates: "",
  sortBy: "collectedAt",
  sortDesc: true,
  page: 0,
  pageSize: 50,
};

type Key = keyof domain.LeadFilter;
export type Chip = { key: string; label: string; clear: Partial<domain.LeadFilter> };

const triState: [Key, string, string][] = [
  ["phone", "Com telefone", "Sem telefone"],
  ["website", "Com website", "Sem website"],
  ["instagram", "Com Instagram", "Sem Instagram"],
  ["address", "Endereço completo", "Endereço incompleto"],
  ["approval", "Atende aos critérios", "Fora dos critérios"],
  ["duplicates", "Possíveis duplicatas", "Sem possíveis duplicatas"],
];

/** Descreve cada filtro ativo e como removê-lo. */
export function activeFilters(f: domain.LeadFilter, extractionName: (id: number) => string): Chip[] {
  const chips: Chip[] = [];
  if (f.extractionId) chips.push({ key: "extractionId", label: `Extração: ${extractionName(f.extractionId)}`, clear: { extractionId: 0 } });
  if (f.validationId) chips.push({ key: "validationId", label: "Perfis da validação", clear: { validationId: 0, instaStatus: "" } });
  for (const key of ["niches", "cities", "regions", "tags", "statuses"] as const) {
    for (const v of f[key]) {
      chips.push({ key: key + v, label: key === "statuses" ? leadStatus[v] : v, clear: { [key]: f[key].filter((x) => x !== v) } });
    }
  }
  for (const [key, yes, no] of triState) {
    if (f[key]) chips.push({ key, label: f[key] === "sim" ? yes : no, clear: { [key]: "" } });
  }
  if (f.minFollowers) chips.push({ key: "min", label: `A partir de ${f.minFollowers.toLocaleString("pt-BR")} seguidores`, clear: { minFollowers: 0 } });
  if (f.maxFollowers) chips.push({ key: "max", label: `Até ${f.maxFollowers.toLocaleString("pt-BR")} seguidores`, clear: { maxFollowers: 0 } });
  if (f.instaStatus) {
    const label = f.instaStatus === "pendente" ? "não validado" : instaStatus[f.instaStatus].label.toLowerCase();
    chips.push({ key: "insta", label: `Instagram ${label}`, clear: { instaStatus: "" } });
  }
  return chips;
}
