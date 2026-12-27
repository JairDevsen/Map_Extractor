import { useEffect, useState } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, AtSign, ChevronLeft, ChevronRight, Copy, Download, Filter, GitMerge, Globe, MapPin, Tag, Trash2, Upload, X } from "lucide-react";
import { api, openLink, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { day, hostOf, instaUser, number, plural } from "../lib/format";
import { useDebounced, useEvent, useLoad, useThrottled } from "../lib/hooks";
import { activeFilters, emptyFilter, leadStatus } from "../lib/labels";
import { DuplicateReview } from "../components/DuplicateReview";
import { ExportDialog, type Scope } from "../components/ExportDialog";
import { copy, LeadDrawer, mapLink } from "../components/LeadDrawer";
import { Button, ConfirmDialog, Dialog, Empty, Field, IconButton, MultiSelect, Notice, NumberInput, SearchBox, type Confirmation } from "../components/ui";

const columns: [string, string, boolean?][] = [
  ["name", "Empresa"],
  ["phone", "Telefone"],
  ["address", "Endereço"],
  ["city", "Cidade"],
  ["niche", "Nicho"],
  ["website", "Website"],
  ["instagram", "Instagram"],
  ["followers", "Seguidores", true],
  ["collectedAt", "Coleta"],
  ["status", "Status"],
];

export function Leads() {
  const { filter, setFilter, run, toast, go } = useApp();
  const [text, setText] = useState(filter.search);
  const search = useDebounced(text, 200);
  useEffect(() => {
    if (search !== filter.search) setFilter({ search });
  }, [search]); // eslint-disable-line react-hooks/exhaustive-deps

  const list = useLoad(() => api.Leads(filter), [filter]);
  const facets = useLoad(api.LeadFacets, []);
  const jobs = useLoad(api.Extractions, []);
  const pairs = useLoad(api.DuplicatePairs, []);
  const refresh = () => {
    list.reload();
    facets.reload();
    pairs.reload();
  };
  const live = useThrottled(refresh, 2500);
  useEvent<{ extractions: unknown[] }>("progress", (p) => p.extractions.length > 0 && live());
  useEvent("extraction", live);
  useEvent("validation", live);
  useEvent("leads", refresh);

  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [open, setOpen] = useState(0);
  const [dialog, setDialog] = useState<"" | "filtros" | "exportar" | "duplicatas" | "etiqueta">("");
  const [tag, setTag] = useState("");
  const [ask, setAsk] = useState<Confirmation>();
  // A seleção vale para o filtro em que foi feita.
  const { page: _p, pageSize: _s, sortBy: _b, sortDesc: _d, ...criteria } = filter;
  const criteriaKey = JSON.stringify(criteria);
  useEffect(() => setPicked(new Set()), [criteriaKey]);

  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const page = list.data?.page ?? 0;
  const pages = Math.max(1, Math.ceil(total / filter.pageSize));
  const ids = [...picked];
  const allHere = items.length > 0 && items.every((l) => picked.has(l.id));
  const jobName = (id: number) => jobs.data?.find((e) => e.id === id)?.name ?? `nº ${id}`;
  const chips = activeFilters(filter, jobName);
  const clear = () => {
    setText("");
    setFilter({ ...emptyFilter, pageSize: filter.pageSize });
  };

  const toggle = (id: number, on: boolean) => {
    const next = new Set(picked);
    if (on) next.add(id);
    else next.delete(id);
    setPicked(next);
  };
  const bulk = (fn: () => Promise<unknown>, msg: string) =>
    run(async () => {
      await fn();
      refresh();
    }, msg);

  const scopes: Scope[] = [];
  if (picked.size) scopes.push({ key: "sel", label: `Selecionados (${number(picked.size)})`, filter: { ids, sortBy: filter.sortBy, sortDesc: filter.sortDesc } });
  if (chips.length || filter.search) scopes.push({ key: "filtro", label: "Resultado do filtro atual", filter });
  scopes.push({ key: "todos", label: "Todos os leads", filter: {} });
  scopes.push({ key: "validados", label: "Aprovados pelo validador", filter: { instaStatus: "aprovado" } });
  for (const e of jobs.data ?? []) scopes.push({ key: `e${e.id}`, label: `Extração: ${e.name}`, filter: { extractionId: e.id } });

  const noLeads = list.data && total === 0 && chips.length === 0 && !filter.search;
  const importCSV = () =>
    run(async () => {
      const r = await api.ImportCSV();
      if (r.chosen) toast(`${plural(r.added, "empresa adicionada", "empresas adicionadas")}, ${plural(r.merged, "já existia", "já existiam")}`);
    });

  return (
    <div className="page fill">
      <header className="page-head">
        <div>
          <h1>Leads</h1>
          <p className="num">{list.data ? plural(total, "empresa", "empresas") : " "}</p>
        </div>
        <div className="row wrap">
          {!!pairs.data?.length && (
            <Button icon={<GitMerge size={16} />} onClick={() => setDialog("duplicatas")}>
              Revisar duplicatas ({pairs.data.length})
            </Button>
          )}
          <Button icon={<Upload size={16} />} onClick={importCSV}>Importar CSV</Button>
          <Button variant="primary" icon={<Download size={16} />} disabled={!!noLeads} onClick={() => setDialog("exportar")}>Exportar</Button>
        </div>
      </header>

      <div style={{ display: "grid", gap: 10 }}>
        <div className="row">
          <SearchBox value={text} onChange={setText} placeholder="Buscar por nome, telefone, cidade, site ou etiqueta" />
          <Button icon={<Filter size={16} />} onClick={() => setDialog("filtros")}>Filtros{chips.length > 0 && ` (${chips.length})`}</Button>
        </div>
        {chips.length > 0 && (
          <div className="tags">
            {chips.map((c) => (
              <span className="tag" key={c.key}>
                <span className="truncate">{c.label}</span>
                <button type="button" aria-label={`Remover filtro ${c.label}`} onClick={() => setFilter(c.clear)}><X size={12} /></button>
              </span>
            ))}
            <Button variant="ghost" onClick={clear}>Limpar tudo</Button>
          </div>
        )}
        {list.error && <Notice tone="error">{list.error}</Notice>}
      </div>

      <section className="leads-panel" aria-label="Lista de leads">
        {picked.size > 0 && (
          <div className="bulk">
            <strong className="num">{plural(picked.size, "selecionada", "selecionadas")}</strong>
            {allHere && picked.size < total && (
              <Button variant="ghost" onClick={() => run(async () => setPicked(new Set(await api.LeadIDs(filter))))}>Selecionar todas as {number(total)}</Button>
            )}
            <span className="grow" />
            <select className="select" style={{ width: "auto" }} aria-label="Mudar status das selecionadas" value="" onChange={(e) => void bulk(() => api.SetLeadStatus(ids, e.target.value), "Status alterado")}>
              <option value="" disabled>Mudar status</option>
              {Object.entries(leadStatus).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select>
            <Button icon={<Tag size={15} />} onClick={() => setDialog("etiqueta")}>Etiquetar</Button>
            <Button icon={<Download size={15} />} onClick={() => setDialog("exportar")}>Exportar</Button>
            <Button
              variant="danger"
              icon={<Trash2 size={15} />}
              onClick={() =>
                setAsk({
                  title: `Excluir ${plural(picked.size, "empresa", "empresas")}?`,
                  text: "Os dados, observações e etiquetas serão apagados deste computador. Não é possível desfazer.",
                  action: "Excluir",
                  danger: true,
                  onConfirm: () => bulk(() => api.DeleteLeads(ids), "Empresas excluídas").then(() => setPicked(new Set())),
                })
              }
            >
              Excluir
            </Button>
            <IconButton label="Limpar seleção" onClick={() => setPicked(new Set())}><X size={16} /></IconButton>
          </div>
        )}

        <div className="table-wrap">
          {noLeads ? (
            <Empty title="Nenhuma empresa ainda" text="Inicie uma extração para coletar empresas, ou importe uma planilha CSV de versões anteriores.">
              <Button variant="primary" onClick={() => go("nova")}>Criar extração</Button>
            </Empty>
          ) : list.data && total === 0 ? (
            <Empty title="Nada corresponde aos filtros" text="Remova algum filtro ou mude o texto da busca.">
              <Button onClick={clear}>Limpar filtros</Button>
            </Empty>
          ) : (
            <table>
              <thead>
                <tr>
                  <th style={{ width: 34 }}>
                    <input
                      type="checkbox"
                      aria-label="Selecionar esta página"
                      checked={allHere}
                      onChange={(e) => {
                        const next = new Set(picked);
                        for (const l of items) e.target.checked ? next.add(l.id) : next.delete(l.id);
                        setPicked(next);
                      }}
                    />
                  </th>
                  {columns.map(([key, label, right]) => {
                    const on = filter.sortBy === key;
                    const Icon = !on ? ArrowUpDown : filter.sortDesc ? ArrowDown : ArrowUp;
                    return (
                      <th key={key} className={right ? "right" : ""} aria-sort={on ? (filter.sortDesc ? "descending" : "ascending") : undefined}>
                        <button type="button" onClick={() => setFilter({ sortBy: key, sortDesc: on ? !filter.sortDesc : key === "followers" || key === "collectedAt" })}>
                          {label} <Icon size={13} />
                        </button>
                      </th>
                    );
                  })}
                  <th><span className="sr-only">Mapa</span></th>
                </tr>
              </thead>
              <tbody>
                {items.map((l) => (
                  <Row key={l.id} lead={l} picked={picked.has(l.id)} onPick={(on) => toggle(l.id, on)} onOpen={() => setOpen(l.id)} onStatus={(s) => bulk(() => api.SetLeadStatus([l.id], s), "Status alterado")} />
                ))}
              </tbody>
            </table>
          )}
        </div>

        {total > 0 && (
          <div className="leads-foot">
            <span className="muted num grow">
              {number(page * filter.pageSize + 1)} a {number(Math.min(total, (page + 1) * filter.pageSize))} de {number(total)}
            </span>
            <label className="row muted">
              Por página
              <select className="select" style={{ width: "auto" }} value={filter.pageSize} onChange={(e) => setFilter({ pageSize: Number(e.target.value) })}>
                {[...new Set([25, 50, 100, 200, filter.pageSize])].sort((a, b) => a - b).map((n) => <option key={n}>{n}</option>)}
              </select>
            </label>
            <IconButton label="Página anterior" disabled={page === 0} onClick={() => setFilter({ page: page - 1 })}><ChevronLeft size={17} /></IconButton>
            <span className="num">{number(page + 1)} de {number(pages)}</span>
            <IconButton label="Próxima página" disabled={page >= pages - 1} onClick={() => setFilter({ page: page + 1 })}><ChevronRight size={17} /></IconButton>
          </div>
        )}
      </section>

      {open > 0 && <LeadDrawer key={open} id={open} onClose={() => setOpen(0)} onChange={refresh} />}
      {dialog === "filtros" && <FilterDialog facets={facets.data} jobs={jobs.data ?? []} onClear={clear} onClose={() => setDialog("")} />}
      {dialog === "exportar" && <ExportDialog scopes={scopes} onClose={() => setDialog("")} />}
      {dialog === "duplicatas" && <DuplicateReview onClose={() => setDialog("")} onChange={refresh} />}
      {dialog === "etiqueta" && (
        <Dialog
          title={`Etiquetar ${plural(picked.size, "empresa", "empresas")}`}
          onClose={() => setDialog("")}
          footer={
            <Button
              variant="primary"
              disabled={!tag.trim()}
              onClick={async () => {
                if (await bulk(() => api.AddTag(ids, tag), "Etiqueta adicionada")) {
                  setTag("");
                  setDialog("");
                }
              }}
            >
              Adicionar etiqueta
            </Button>
          }
        >
          <Field label="Etiqueta">{(id) => <><input id={id} className="input" data-autofocus list="etiquetas" value={tag} onChange={(e) => setTag(e.target.value)} /><datalist id="etiquetas">{facets.data?.tags.map((t) => <option key={t} value={t} />)}</datalist></>}</Field>
        </Dialog>
      )}
      {ask && <ConfirmDialog ask={ask} onClose={() => setAsk(undefined)} />}
    </div>
  );
}

function Row({ lead: l, picked, onPick, onOpen, onStatus }: { lead: domain.Lead; picked: boolean; onPick: (on: boolean) => void; onOpen: () => void; onStatus: (s: string) => void }) {
  const { run } = useApp();
  return (
    <tr className={picked ? "selected" : ""}>
      <td><input type="checkbox" aria-label={`Selecionar ${l.name}`} checked={picked} onChange={(e) => onPick(e.target.checked)} /></td>
      <td className="truncate" title={l.name}><button type="button" className="link-cell truncate" onClick={onOpen}>{l.name}</button></td>
      <td className="num">
        {l.phone && <span className="phone-cell">{l.phone}<IconButton label={`Copiar telefone de ${l.name}`} onClick={() => run(() => copy(l.phone), "Telefone copiado")}><Copy size={14} /></IconButton></span>}
      </td>
      <td className="truncate" title={l.address}>{l.address}</td>
      <td className="truncate">{l.city}{l.state && `, ${l.state}`}</td>
      <td className="truncate">{l.niche}</td>
      <td className="truncate">{l.website && <button type="button" className="link-cell truncate" title={`Abrir ${l.website}`} onClick={() => run(() => openLink(l.website))}><Globe size={13} style={{ verticalAlign: -2 }} /> {hostOf(l.website)}</button>}</td>
      <td className="truncate">{l.instagram && <button type="button" className="link-cell truncate" title={`Abrir ${l.instagram}`} onClick={() => run(() => openLink(l.instagram))}><AtSign size={13} style={{ verticalAlign: -2 }} /> {instaUser(l.instagram).slice(1)}</button>}</td>
      <td className="right num">{l.followers >= 0 && number(l.followers)}</td>
      <td className="num">{day(l.collectedAt)}</td>
      <td>
        <select className="select" style={{ width: 126 }} aria-label={`Status de ${l.name}`} value={l.status} onChange={(e) => onStatus(e.target.value)}>
          {Object.entries(leadStatus).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
      </td>
      <td><IconButton label={`Ver ${l.name} no mapa`} onClick={() => run(() => openLink(mapLink(l)))}><MapPin size={15} /></IconButton></td>
    </tr>
  );
}

function FilterDialog({ facets, jobs, onClear, onClose }: { facets?: domain.LeadFacets; jobs: domain.Extraction[]; onClear: () => void; onClose: () => void }) {
  const { filter: f, setFilter } = useApp();
  const tri = (key: "phone" | "website" | "instagram" | "address" | "approval" | "duplicates", label: string, yes = "Com", no = "Sem") => (
    <Field label={label}>
      {(id) => (
        <select id={id} className="select" value={f[key]} onChange={(e) => setFilter({ [key]: e.target.value })}>
          <option value="">Todos</option>
          <option value="sim">{yes}</option>
          <option value="nao">{no}</option>
        </select>
      )}
    </Field>
  );
  return (
    <Dialog kind="modal wide" title="Filtros" onClose={onClose} footer={<><Button variant="ghost" onClick={onClear}>Limpar tudo</Button><Button variant="primary" onClick={onClose}>Ver resultados</Button></>}>
      <div className="filters">
        <Field label="Extração">
          {(id) => (
            <select id={id} className="select" value={f.extractionId} onChange={(e) => setFilter({ extractionId: Number(e.target.value) })}>
              <option value={0}>Todas</option>
              {jobs.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
            </select>
          )}
        </Field>
        <MultiSelect label="Nicho" options={facets?.niches ?? []} value={f.niches} onChange={(niches) => setFilter({ niches })} />
        <MultiSelect label="Cidade" options={facets?.cities ?? []} value={f.cities} onChange={(cities) => setFilter({ cities })} />
        <MultiSelect label="Região pesquisada" options={facets?.regions ?? []} value={f.regions} onChange={(regions) => setFilter({ regions })} />
        <MultiSelect label="Status" options={Object.keys(leadStatus)} text={(s) => leadStatus[s]} value={f.statuses} onChange={(statuses) => setFilter({ statuses })} />
        <MultiSelect label="Etiqueta" options={facets?.tags ?? []} value={f.tags} onChange={(tags) => setFilter({ tags })} />
        {tri("phone", "Telefone")}
        {tri("website", "Website")}
        {tri("instagram", "Instagram")}
        {tri("address", "Endereço", "Completo", "Incompleto")}
        {tri("approval", "Critérios da extração", "Atende", "Não atende")}
        {tri("duplicates", "Possíveis duplicatas", "Só as suspeitas", "Ocultar suspeitas")}
        <Field label="Validação do Instagram">
          {(id) => (
            <select id={id} className="select" value={f.instaStatus} onChange={(e) => setFilter({ instaStatus: e.target.value })}>
              <option value="">Todas</option>
              <option value="aprovado">Aprovado</option>
              <option value="rejeitado">Rejeitado</option>
              <option value="indisponivel">Indisponível</option>
              <option value="pendente">Não validado</option>
            </select>
          )}
        </Field>
        <Field label="Mínimo de seguidores">{(id) => <NumberInput id={id} min={0} max={1e9} value={f.minFollowers} onChange={(minFollowers) => setFilter({ minFollowers })} />}</Field>
        <Field label="Máximo de seguidores" hint="0 não limita">{(id) => <NumberInput id={id} min={0} max={1e9} value={f.maxFollowers} onChange={(maxFollowers) => setFilter({ maxFollowers })} />}</Field>
      </div>
    </Dialog>
  );
}
