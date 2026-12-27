import { useEffect, useRef, useState } from "react";
import { Play, X } from "lucide-react";
import { api, type app, type domain, type geocode } from "../lib/api";
import { useApp } from "../lib/context";
import { clampRadius, emptyDraft, MAX_RADIUS, MIN_RADIUS, radiusToSlider, sliderToRadius } from "../lib/draft";
import { decimal, minutes, number, parseDecimal, plural } from "../lib/format";
import { useDebounced } from "../lib/hooks";
import { density as densities } from "../lib/labels";
import { Button, Check, Field, IconButton, Notice, NumberInput, Segmented, TagInput } from "../components/ui";
import { NichePicker } from "../components/NichePicker";
import { PlaceSearch } from "../components/PlaceSearch";
import { RegionMap } from "../components/RegionMap";

const tri: [string, string][] = [
  ["", "Tanto faz"],
  ["sim", "Com"],
  ["nao", "Sem"],
];

export function NewExtraction() {
  const { draft, setDraft, settings, run, showExtraction, toast } = useApp();
  const [active, setActive] = useState(0);
  const [focus, setFocus] = useState(draft.regions.length ? 1 : 0);
  const [preview, setPreview] = useState<app.PlanPreview>();
  const [tilesOk, setTilesOk] = useState(true);
  const latest = useRef(draft);
  latest.current = draft;

  const settled = useDebounced(draft, 180);
  useEffect(() => {
    let current = true;
    void run(async () => {
      const p = await api.PreviewPlan(settled);
      if (current) setPreview(p);
    });
    return () => void (current = false);
  }, [settled, settings.workers, run]);

  const setRegions = (regions: domain.Region[]) => {
    latest.current = { ...latest.current, regions };
    setDraft({ regions });
  };
  const patch = (i: number, p: Partial<domain.Region>) => setRegions(latest.current.regions.map((r, j) => (j === i ? { ...r, ...p } : r)));

  const addRegion = (p: { lat: number; lng: number; label: string; city?: string; state?: string; country?: string }) => {
    const region: domain.Region = { name: p.label, city: p.city ?? "", state: p.state ?? "", country: p.country ?? "", lat: p.lat, lng: p.lng, radiusKm: settings.defaultRadiusKm };
    setRegions([...latest.current.regions, region]);
    setActive(latest.current.regions.length - 1);
    return latest.current.regions.length - 1;
  };
  const describe = async (index: number, lat: number, lng: number) => {
    const at = (r?: domain.Region) => r?.lat === lat && r?.lng === lng;
    const place = await api.ReversePlace(lat, lng).catch(() => undefined);
    // O usuário pode ter movido ou removido a região enquanto a resposta vinha.
    if (!place?.label || !at(latest.current.regions[index])) return;
    patch(index, { name: place.label, city: place.city, state: place.state, country: place.country });
  };
  const pickOnMap = (lat: number, lng: number) => void describe(addRegion({ lat, lng, label: `Ponto ${latest.current.regions.length + 1}` }), lat, lng);
  const move = (i: number, lat: number, lng: number) => {
    setActive(i);
    patch(i, { lat, lng });
    void describe(i, lat, lng);
  };
  const pickPlace = (p: geocode.Place) => {
    addRegion(p);
    setFocus((f) => f + 1);
  };
  const removeRegion = (i: number) => {
    setRegions(draft.regions.filter((_, j) => j !== i));
    setActive((a) => Math.max(0, a >= i ? a - 1 : a));
  };

  const start = () =>
    run(async () => {
      const id = await api.StartExtraction(draft);
      toast("Extração iniciada");
      showExtraction(id);
      setDraft({ name: "" });
    });

  const cells = preview?.regions.reduce((n, r) => n + r.cells.length, 0) ?? 0;
  const setCriteria = (c: Partial<domain.Criteria>) => setDraft({ criteria: { ...draft.criteria, ...c } });

  return (
    <div className="builder">
      <div className="map-area" style={{ order: 2 }}>
        <RegionMap regions={draft.regions} active={active} plans={preview?.regions ?? []} attribution={settings.tileAttribution} focus={focus} onPick={pickOnMap} onMove={move} onSelect={setActive} onTiles={setTilesOk} />
        <PlaceSearch onPick={pickPlace} />
        {(!tilesOk || draft.regions.length === 0) && (
          <p className="map-note" role="status">
            {tilesOk ? "Busque um lugar acima ou clique no mapa para marcar o centro da pesquisa." : "O desenho do mapa não carregou; verifique a internet. As regiões e a busca de municípios continuam funcionando."}
          </p>
        )}
      </div>

      <div className="builder-form" style={{ order: 1 }}>
        <div className="builder-scroll">
          <div className="row">
            <h1 className="grow">Nova extração</h1>
            {(draft.regions.length > 0 || draft.niches.length > 0) && (
              <Button
                variant="ghost"
                onClick={() => {
                  setDraft(emptyDraft(settings));
                  setActive(0);
                }}
              >
                Limpar
              </Button>
            )}
          </div>

          <section className="builder-section" aria-labelledby="s-onde">
            <h2 id="s-onde">Onde procurar</h2>
            {draft.regions.length === 0 && <p className="muted">Nenhuma região marcada. Você pode somar quantas quiser.</p>}
            {draft.regions.map((r, i) => (
              <RegionCard key={i} region={r} active={i === active} areaKm2={preview?.regions[i]?.areaKm2} points={preview?.regions[i]?.cells.length} onChange={(p) => patch(i, p)} onRemove={() => removeRegion(i)}
                onSelect={() => {
                  setActive(i);
                  setFocus((f) => f + 1);
                }}
              />
            ))}
            <div className="field">
              <span className="label">Densidade das buscas</span>
              <Segmented label="Densidade das buscas" value={draft.density} options={Object.entries(densities).map(([k, v]) => [k, v.label])} onChange={(density) => setDraft({ density })} />
              <span className="hint">{densities[draft.density]?.hint}</span>
            </div>
          </section>

          <section className="builder-section" aria-labelledby="s-oque">
            <h2 id="s-oque">O que procurar</h2>
            <NichePicker value={draft.niches} onChange={(niches) => setDraft({ niches })} />
            <Field label="Excluir empresas com estas palavras" hint="Vale para o nome e a categoria. A empresa é guardada como fora dos critérios.">
              {(id) => <TagInput id={id} value={draft.excludeKeywords} onChange={(excludeKeywords) => setDraft({ excludeKeywords })} placeholder="hospital, faculdade" />}
            </Field>
          </section>

          <section className="builder-section" aria-labelledby="s-criterios">
            <h2 id="s-criterios">Critérios de aprovação</h2>
            <p className="muted">Nada é jogado fora: quem não atender fica salvo como fora dos critérios.</p>
            <div className="criteria">
              {(["phone", "website", "instagram", "address"] as const).map((k) => (
                <CriteriaRow key={k} label={{ phone: "Telefone", website: "Website", instagram: "Instagram", address: "Endereço completo" }[k]} value={draft.criteria[k]} onChange={(v) => setCriteria({ [k]: v })} />
              ))}
            </div>
            <Check label="Procurar o Instagram no site da empresa" hint="Visita o site quando o Google Maps não mostra o perfil." checked={draft.searchWebsites} onChange={(searchWebsites) => setDraft({ searchWebsites })} />
            <Check label="Validar seguidores ao terminar" hint={settings.validatorEnabled ? "Conta os seguidores dos aprovados que têm Instagram." : "O validador está desativado em Configurações."} disabled={!settings.validatorEnabled} checked={draft.autoValidate && settings.validatorEnabled} onChange={(autoValidate) => setDraft({ autoValidate })} />
            {draft.autoValidate && settings.validatorEnabled && (
              <Field label="Mínimo de seguidores">{(id) => <NumberInput id={id} min={0} max={1e9} value={draft.minFollowers} onChange={(minFollowers) => setDraft({ minFollowers })} />}</Field>
            )}
          </section>

          <section className="builder-section" aria-labelledby="s-revisao">
            <h2 id="s-revisao">Revisão</h2>
            <Field label="Nome da extração">{(id) => <input id={id} className="input" value={draft.name} placeholder="Opcional" onChange={(e) => setDraft({ name: e.target.value })} />}</Field>
            <Field label="Máximo de empresas por busca" hint="0 traz tudo o que o Google Maps listar, até cerca de 120 por busca. As que ficarem fora do raio também contam.">
              {(id) => <NumberInput id={id} min={0} max={500} value={draft.maxPerSearch} onChange={(maxPerSearch) => setDraft({ maxPerSearch })} />}
            </Field>
            {preview && preview.terms.length > 0 && (
              <div className="field">
                <span className="label">Termos que serão pesquisados</span>
                <div className="tags">
                  {draft.niches.flatMap((n) =>
                    [n.name, ...n.keywords].map((t, k) => (
                      <span className="tag" key={n.name + t}>
                        {t}
                        <button
                          type="button"
                          aria-label={`Não pesquisar ${t}`}
                          onClick={() =>
                            setDraft({
                              niches: draft.niches.flatMap((m) => {
                                if (m !== n) return [m];
                                if (k > 0) return [{ ...m, keywords: m.keywords.filter((x) => x !== t) }];
                                // Sem o termo principal, o primeiro sinônimo assume o lugar.
                                return m.keywords.length ? [{ ...m, id: 0, name: m.keywords[0], keywords: m.keywords.slice(1) }] : [];
                              }),
                            })
                          }
                        >
                          <X size={12} />
                        </button>
                      </span>
                    )),
                  )}
                </div>
              </div>
            )}
            <Notice>
              A cobertura é aproximada. O Google Maps mostra no máximo cerca de 120 empresas por busca, então a região é dividida nos pontos exibidos no mapa. O raio é aplicado à posição de cada empresa encontrada.
            </Notice>
          </section>
        </div>

        <div className="builder-foot">
          {preview && preview.searches > 0 && !preview.problem ? (
            <p className="num">
              <strong>{plural(preview.searches, "busca", "buscas")}</strong> <span className="muted">({plural(preview.terms.length, "termo", "termos")} em {plural(cells, "ponto", "pontos")}). Cerca de {minutes(preview.searchMinutes)}, mais {decimal(preview.secondsPerCompany)} s por empresa.</span>
            </p>
          ) : (
            <p className="muted">{preview?.problem ? preview.problem.charAt(0).toUpperCase() + preview.problem.slice(1) + "." : "Calculando…"}</p>
          )}
          <Button variant="primary large" icon={<Play size={17} />} disabled={!preview || !!preview.problem || settled !== draft} onClick={start}>
            Iniciar extração
          </Button>
        </div>
      </div>
    </div>
  );
}

function CriteriaRow({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <>
      <span>{label}</span>
      <Segmented label={label} value={value} options={tri} onChange={onChange} />
    </>
  );
}

type RegionProps = { region: domain.Region; active: boolean; areaKm2?: number; points?: number; onChange: (p: Partial<domain.Region>) => void; onRemove: () => void; onSelect: () => void };

function RegionCard({ region: r, active, areaKm2, points, onChange, onRemove, onSelect }: RegionProps) {
  const [coords, setCoords] = useState("");
  useEffect(() => setCoords(`${r.lat.toFixed(5)}, ${r.lng.toFixed(5)}`), [r.lat, r.lng]);
  const applyCoords = () => {
    const [lat, lng] = coords.split(/[,;]\s*|\s+/).map(parseDecimal);
    if (Math.abs(lat) <= 85 && Math.abs(lng) <= 180) onChange({ lat, lng });
    else setCoords(`${r.lat.toFixed(5)}, ${r.lng.toFixed(5)}`);
  };
  return (
    <div className={`region ${active ? "active" : ""}`}>
      <div className="region-head">
        <button type="button" className="name truncate" title={`Ver ${r.name} no mapa`} onClick={onSelect}>
          {r.name}
        </button>
        <IconButton label={`Remover ${r.name}`} onClick={onRemove}>
          <X size={15} />
        </IconButton>
      </div>
      <div className="radius">
        <input type="range" min={0} max={1000} aria-label={`Raio de ${r.name}`} aria-valuetext={`${decimal(r.radiusKm)} km`} value={radiusToSlider(r.radiusKm)} onChange={(e) => onChange({ radiusKm: sliderToRadius(e.target.valueAsNumber) })} />
        <span className="row">
          <NumberInput label={`Raio de ${r.name} em quilômetros`} min={MIN_RADIUS} max={MAX_RADIUS} step={0.5} value={r.radiusKm} onChange={(km) => onChange({ radiusKm: clampRadius(km) })} /> km
        </span>
      </div>
      {active && (
        <Field label="Coordenadas">
          {(id) => <input id={id} className="input num" value={coords} onChange={(e) => setCoords(e.target.value)} onBlur={applyCoords} onKeyDown={(e) => e.key === "Enter" && applyCoords()} />}
        </Field>
      )}
      <span className="muted small num">
        {areaKm2 !== undefined && points !== undefined && `Aproximadamente ${areaKm2 < 10 ? decimal(areaKm2) : number(areaKm2)} km², em ${plural(points, "ponto de busca", "pontos de busca")}`}
      </span>
    </div>
  );
}
