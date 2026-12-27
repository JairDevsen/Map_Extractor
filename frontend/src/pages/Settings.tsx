import { useState } from "react";
import { FolderOpen } from "lucide-react";
import { api, errorText, type config } from "../lib/api";
import { useApp } from "../lib/context";
import { useEvent, useLoad } from "../lib/hooks";
import { density } from "../lib/labels";
import { Button, Check, ConfirmDialog, Field, IconButton, Notice, NumberInput, Segmented, type Confirmation } from "../components/ui";

export function SettingsPage() {
  const { boot, settings, setSettings, run, toast } = useApp();
  const [s, setS] = useState(settings);
  const [error, setError] = useState("");
  const [ask, setAsk] = useState<Confirmation>();
  const [browser, setBrowser] = useState<{ ok: boolean; text: string }>();
  const found = useLoad(api.DetectBrowsers, []);
  useEvent<string>("browserStatus", (text) => setBrowser({ ok: true, text }));
  const dirty = JSON.stringify(s) !== JSON.stringify(settings);
  const set = (p: Partial<config.Settings>) => setS((old) => ({ ...old, ...p }));

  const save = async () => {
    try {
      const saved = await api.SaveSettings(s);
      setSettings(saved);
      setS(saved);
      setError("");
      toast("Configurações salvas");
    } catch (e) {
      setError(errorText(e));
    }
  };
  const number = (key: { [K in keyof config.Settings]: config.Settings[K] extends number ? K : never }[keyof config.Settings], label: string, min: number, max: number, unit = "", hint = "", scale = 1) => (
    <Field label={label} hint={hint}>
      {(id) => (
        <span className="with-unit">
          <NumberInput id={id} min={min} max={max} step={scale > 1 ? 0.5 : 1} value={s[key] / scale} onChange={(v) => set({ [key]: Math.round(v * scale) })} /> {unit}
        </span>
      )}
    </Field>
  );
  const tryBrowser = async (action: () => Promise<string>) => {
    setBrowser(undefined);
    try {
      setBrowser({ ok: true, text: await action() });
    } catch (e) {
      setBrowser({ ok: false, text: errorText(e) });
    }
  };

  return (
    <div className="page">
      <header className="page-head">
        <h1>Configurações</h1>
        <Button variant="ghost" onClick={() => run(async () => setS({ ...(await api.DefaultSettings()), theme: s.theme }))}>
          Restaurar valores padrão
        </Button>
      </header>
      <div className="settings">
        <section className="panel">
          <h2>Interface</h2>
          <div className="settings-grid">
            <div className="field">
              <span className="label">Tema</span>
              <Segmented label="Tema" value={s.theme} onChange={(theme) => set({ theme })} options={[["escuro", "Escuro"], ["claro", "Claro"], ["sistema", "Do sistema"]]} />
            </div>
            {number("pageSize", "Leads por página", 10, 500)}
          </div>
        </section>

        <section className="panel">
          <h2>Navegador</h2>
          <Field label="Caminho do navegador" hint="Deixe vazio para usar o Chrome, Chromium, Edge ou Brave encontrado no computador.">
            {(id) => (
              <>
                <input id={id} className="input" list="navegadores" value={s.browserPath} placeholder={found.data?.[0] ? `Automático: ${found.data[0].name}` : "Nenhum navegador encontrado"} onChange={(e) => set({ browserPath: e.target.value })} />
                <datalist id="navegadores">{found.data?.map((b) => <option key={b.path} value={b.path}>{b.name}</option>)}</datalist>
              </>
            )}
          </Field>
          <Check label="Trabalhar sem mostrar a janela do navegador" hint={boot.os === "linux" ? "Se as extrações travarem no Wayland, mostre a janela." : "Desmarque para acompanhar as páginas sendo abertas."} checked={s.headless} onChange={(headless) => set({ headless })} />
          <div className="row wrap">
            <Button onClick={() => tryBrowser(async () => `Funcionando: ${await api.TestBrowser(s.browserPath, s.headless)}`)}>Testar navegador</Button>
            <Button onClick={() => tryBrowser(async () => (await api.InstallChromium(), "Chromium instalado. Ele será usado automaticamente."))}>Baixar Chromium próprio</Button>
          </div>
          {browser && <Notice tone={browser.ok ? "" : "error"}>{browser.text}</Notice>}
        </section>

        <section className="panel">
          <h2>Desempenho</h2>
          <div className="settings-grid">
            {number("workers", "Workers", 1, 6, "", "Cada worker abre uma aba e usa cerca de 300 MB de memória. Comece com 1.")}
            {number("maxActiveExtractions", "Extrações simultâneas", 1, 6, "", "As demais aguardam na fila.")}
          </div>
          <Check label="Retomar extrações ao abrir o aplicativo" checked={s.resumeOnStart} onChange={(resumeOnStart) => set({ resumeOnStart })} />
        </section>

        <section className="panel">
          <h2>Mecanismo de extração</h2>
          <div className="settings-grid">
            {number("delayMinMs", "Intervalo mínimo entre páginas", 1, 120, "s", "Intervalos maiores reduzem a chance de o Google limitar o acesso.", 1000)}
            {number("delayMaxMs", "Intervalo máximo entre páginas", 1, 120, "s", "", 1000)}
            {number("regionCooldownSec", "Pausa ao mudar de região", 0, 600, "s")}
            {number("navTimeoutSec", "Tempo limite das páginas", 5, 180, "s")}
            {number("siteTimeoutSec", "Tempo limite dos sites", 3, 120, "s")}
            {number("maxRetries", "Tentativas por página", 1, 10)}
            {number("maxSubdivisions", "Divisões de áreas cheias", 0, 3, "", "Quando uma busca atinge o limite do Google Maps, a área é dividida em sete menores.")}
            {number("defaultRadiusKm", "Raio inicial das regiões", 1, 100, "km")}
            {number("defaultMaxPerQuery", "Máximo por busca em novas extrações", 0, 500, "", "0 não limita.")}
            <Field label="Densidade em novas extrações">
              {(id) => (
                <select id={id} className="select" value={s.defaultDensity} onChange={(e) => set({ defaultDensity: e.target.value })}>
                  {Object.entries(density).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
                </select>
              )}
            </Field>
          </div>
          <Check label="Abrir no navegador os sites que dependem de JavaScript" hint="Encontra mais perfis de Instagram, com maior consumo de memória." checked={s.siteBrowserScan} onChange={(siteBrowserScan) => set({ siteBrowserScan })} />
        </section>

        <section className="panel">
          <h2>Validador de Instagram</h2>
          <Check label="Validador ativo" checked={s.validatorEnabled} onChange={(validatorEnabled) => set({ validatorEnabled })} />
          <div className="settings-grid">
            {number("minFollowers", "Mínimo de seguidores", 0, 1e9)}
            {number("validatorDelaySec", "Intervalo entre perfis", 3, 600, "s")}
            {number("reuseDays", "Reaproveitar contagens por", 0, 365, "dias", "0 sempre consulta de novo.")}
          </div>
        </section>

        <section className="panel">
          <h2>Exportação</h2>
          <Field label="Pasta padrão dos resultados">
            {(id) => (
              <div className="row">
                <input id={id} className="input" value={s.exportDir} onChange={(e) => set({ exportDir: e.target.value })} />
                <IconButton label="Escolher pasta" onClick={() => run(async () => { const d = await api.PickDirectory(s.exportDir); if (d) set({ exportDir: d }); })}><FolderOpen size={17} /></IconButton>
              </div>
            )}
          </Field>
          <div className="settings-grid">
            <div className="field">
              <span className="label">Formato padrão</span>
              <Segmented label="Formato padrão" value={s.exportFormat} onChange={(exportFormat) => set({ exportFormat })} options={[["csv", "CSV"], ["xlsx", "Excel"], ["json", "JSON"]]} />
            </div>
            <div className="field">
              <span className="label">Separador do CSV</span>
              <Segmented label="Separador do CSV" value={s.csvDelimiter} onChange={(csvDelimiter) => set({ csvDelimiter })} options={[[",", "Vírgula"], [";", "Ponto e vírgula"]]} />
              <span className="hint">O Excel em português abre melhor com ponto e vírgula. A vírgula mantém o formato das versões anteriores.</span>
            </div>
          </div>
          <Check label="Marcar o CSV como UTF-8 para o Excel" hint="Corrige acentos trocados ao abrir a planilha." checked={s.csvBom} onChange={(csvBom) => set({ csvBom })} />
          <div className="field">
            <span className="label">Colunas padrão</span>
            <div className="columns-pick">
              {boot.columns.map((c) => (
                <Check key={c.key} label={c.label} checked={s.exportCols.includes(c.key)} onChange={(on) => set({ exportCols: on ? boot.columns.map((x) => x.key).filter((k) => k === c.key || s.exportCols.includes(k)) : s.exportCols.filter((k) => k !== c.key) })} />
              ))}
            </div>
          </div>
        </section>

        <section className="panel">
          <h2>Localização e mapas</h2>
          <Field label="Busca de endereços" hint="Os três são gratuitos e não exigem chave. Os serviços públicos têm limite de uso; municípios brasileiros funcionam sempre, sem internet.">
            {(id) => (
              <select id={id} className="select" value={s.geocoderProvider} onChange={(e) => set({ geocoderProvider: e.target.value, geocoderUrl: "" })}>
                <option value="photon">Photon: sugere endereços durante a digitação</option>
                <option value="nominatim">Nominatim: busca endereços ao apertar Enter</option>
                <option value="offline">Somente municípios, sem consultar a internet</option>
              </select>
            )}
          </Field>
          {s.geocoderProvider !== "offline" && (
            <Field label="Servidor próprio de endereços">{(id) => <input id={id} className="input" value={s.geocoderUrl} placeholder="Vazio usa o servidor público" onChange={(e) => set({ geocoderUrl: e.target.value })} />}</Field>
          )}
          <Field label="Servidor do mapa" hint="Se o servidor exigir chave, escreva {key} no endereço e defina a variável de ambiente MAP_EXTRACTOR_TILES_KEY. A chave não é gravada.">
            {(id) => <input id={id} className="input" value={s.tileUrl} onChange={(e) => set({ tileUrl: e.target.value })} />}
          </Field>
          <Field label="Crédito exibido no mapa">{(id) => <input id={id} className="input" value={s.tileAttribution} onChange={(e) => set({ tileAttribution: e.target.value })} />}</Field>
          <div><Button onClick={() => run(api.ClearMapCache, "Mapas guardados apagados")}>Apagar mapas guardados</Button></div>
        </section>

        <section className="panel">
          <h2>Seus dados</h2>
          <p>Tudo fica neste computador. Telefones e perfis podem identificar pessoas: pela LGPD, use-os apenas para contato comercial legítimo e apague-os quando alguém pedir.</p>
          <div className="row wrap">
            <Button icon={<FolderOpen size={15} />} onClick={() => run(api.OpenDataDir)}>Abrir pasta dos dados</Button>
            <Button variant="danger" onClick={() => setAsk({ title: "Apagar todos os leads?", text: "Todas as empresas, observações e etiquetas serão apagadas deste computador. Arquivos já exportados não são afetados. Não é possível desfazer.", action: "Apagar todos os leads", danger: true, onConfirm: () => run(api.DeleteAllLeads, "Todos os leads foram apagados") })}>Apagar todos os leads</Button>
          </div>
        </section>

        <section className="panel">
          <h2>Sobre</h2>
          <dl className="detail-list">
            <dt>Versão</dt><dd>{boot.version}</dd>
            <dt>Projeto</dt><dd><a href="https://github.com/JairDevsen/Map_Extractor">github.com/JairDevsen/Map_Extractor</a></dd>
            <dt>Dados</dt><dd>{boot.dataDir}</dd>
            <dt>Mapas</dt><dd>Leaflet e OpenStreetMap</dd>
          </dl>
        </section>

        {error && <Notice tone="error">{error}</Notice>}
        {dirty && (
          <div className="save-bar" role="status">
            <span>Há alterações não salvas.</span>
            <div className="row">
              <Button onClick={() => { setS(settings); setError(""); }}>Desfazer</Button>
              <Button variant="primary" onClick={save}>Salvar configurações</Button>
            </div>
          </div>
        )}
      </div>
      {ask && <ConfirmDialog ask={ask} onClose={() => setAsk(undefined)} />}
    </div>
  );
}
