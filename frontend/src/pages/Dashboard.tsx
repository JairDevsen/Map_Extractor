import { useState } from "react";
import { MapPinned } from "lucide-react";
import { api } from "../lib/api";
import { useApp } from "../lib/context";
import { number, plural } from "../lib/format";
import { useEvent, useLoad, useThrottled } from "../lib/hooks";
import { leadStatus } from "../lib/labels";
import { BarList, EvolutionChart } from "../components/charts";
import { JobCard } from "../components/JobCard";
import { Button, Empty, Notice, Segmented } from "../components/ui";

export function Dashboard() {
  const { go, showLeads, progress } = useApp();
  const [days, setDays] = useState("30");
  const { data: d, error, reload } = useLoad(() => api.Dashboard(Number(days)), [days]);
  const refresh = useThrottled(reload, 1500);
  useEvent("progress", refresh);
  useEvent("extraction", refresh);
  useEvent("validation", refresh);

  if (error) return <div className="page"><Notice tone="error">{error}</Notice></div>;
  if (!d) return null;
  if (d.leads === 0 && progress.extractions.length === 0)
    return (
      <div className="page">
        <h1>Dashboard</h1>
        <div className="panel">
          <Empty title="Comece marcando uma região no mapa" text="Escolha onde procurar e quais nichos interessam. As empresas encontradas aparecem aqui conforme são coletadas.">
            <Button variant="primary large" icon={<MapPinned size={17} />} onClick={() => go("nova")}>
              Criar a primeira extração
            </Button>
          </Empty>
        </div>
      </div>
    );

  const figures: [string, number, string][] = [
    ["Encontradas", d.found, "Total listado pelas buscas dentro das regiões, incluindo repetidas"],
    ["Processadas", d.processed, "Empresas já lidas ou reconhecidas como repetidas"],
    ["Leads aprovados", d.approved, "Atendem aos critérios de ao menos uma extração"],
    ["Fora dos critérios", d.discarded, "Salvas, mas não atendem aos critérios"],
    ["Duplicatas", d.duplicates, "Já existiam em outra busca, cidade ou nicho"],
    ["Com telefone", d.withPhone, ""],
    ["Com website", d.withWebsite, ""],
    ["Com Instagram", d.withInstagram, ""],
    ["Em andamento", d.running, d.queued ? `${plural(d.queued, "extração", "extrações")} na fila` : ""],
  ];

  return (
    <div className="page">
      <header className="page-head">
        <h1>Dashboard</h1>
        <Button variant="primary" icon={<MapPinned size={16} />} onClick={() => go("nova")}>
          Nova extração
        </Button>
      </header>

      <section className="panel headline" aria-label="Indicadores">
        <div className="lead-figure">
          <strong className="num">{number(d.potential)}</strong>
          <h2>{d.potential === 1 ? "empresa pronta para contato" : "empresas prontas para contato"}</h2>
          <p className="muted">Aprovadas, com telefone e ainda não abordadas.</p>
          <div style={{ marginTop: 10 }}>
            <Button onClick={() => showLeads({ approval: "sim", phone: "sim", statuses: ["novo", "qualificado"] })}>Ver empresas</Button>
          </div>
        </div>
        <dl className="figures">
          {figures.map(([label, value, hint]) => (
            <div key={label} title={hint || undefined}>
              <dt>{label}</dt>
              <dd className="num">{number(value)}</dd>
            </div>
          ))}
        </dl>
      </section>

      {d.pendingReview > 0 && (
        <Notice tone="warn">
          <div className="row wrap">
            <span className="grow">{plural(d.pendingReview, "par de empresas parece repetido", "pares de empresas parecem repetidos")} e precisa da sua decisão.</span>
            <Button onClick={() => showLeads({ duplicates: "sim" })}>Revisar</Button>
          </div>
        </Notice>
      )}

      {progress.extractions.map((e) => (
        <section className="panel" key={e.id}>
          <JobCard job={e} compact />
        </section>
      ))}

      <section className="panel">
        <div className="panel-head">
          <h2>Leads coletados por dia</h2>
          <Segmented label="Período" value={days} options={[["7", "7 dias"], ["30", "30 dias"], ["90", "90 dias"]]} onChange={setDays} />
        </div>
        <div className="legend" style={{ marginBottom: 8 }}>
          <span><i style={{ background: "var(--series-1)" }} />Coletados</span>
          <span><i style={{ background: "var(--series-2)" }} />Aprovados</span>
        </div>
        <EvolutionChart data={d.evolution} />
      </section>

      <div className="grid-2">
        <section className="panel">
          <div className="panel-head"><h2>Leads por nicho</h2></div>
          <BarList items={d.byNiche} onPick={(n) => showLeads({ niches: [n] })} />
        </section>
        <section className="panel">
          <div className="panel-head"><h2>Leads por cidade</h2></div>
          <BarList items={d.byCity} onPick={(c) => showLeads({ cities: [c] })} />
        </section>
        <section className="panel">
          <div className="panel-head"><h2>Dados disponíveis</h2></div>
          <BarList
            total={d.leads}
            items={[
              { name: "Telefone", count: d.withPhone },
              { name: "Website", count: d.withWebsite },
              { name: "Instagram", count: d.withInstagram },
              { name: "Endereço completo", count: d.withAddress },
            ]}
          />
        </section>
        <section className="panel">
          <div className="panel-head"><h2>Etapa comercial</h2></div>
          <BarList
            items={d.byStatus.map((s) => ({ ...s, name: leadStatus[s.name] ?? s.name }))}
            onPick={(label) => showLeads({ statuses: Object.keys(leadStatus).filter((k) => leadStatus[k] === label) })}
          />
        </section>
      </div>
    </div>
  );
}
