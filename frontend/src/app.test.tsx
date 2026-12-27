import { beforeEach, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { emit } from "./test/setup";
import { Root } from "./App";
import * as App from "../wailsjs/go/app/App";

vi.mock("../wailsjs/go/app/App");
// O jsdom não desenha em canvas; o mapa de verdade é conferido no aplicativo.
vi.mock("./components/RegionMap", () => ({ RegionMap: () => null }));
const api = vi.mocked(App);

const settings = {
  theme: "escuro", pageSize: 50, exportDir: "/tmp", exportFormat: "csv", exportCols: ["name", "phone"], csvDelimiter: ",", csvBom: false, browserPath: "", headless: true, workers: 1, maxActiveExtractions: 1,
  resumeOnStart: false, delayMinMs: 2000, delayMaxMs: 5000, regionCooldownSec: 5, navTimeoutSec: 45, siteTimeoutSec: 15, maxRetries: 3, maxSubdivisions: 1, defaultRadiusKm: 5, defaultMaxPerQuery: 0,
  defaultDensity: "equilibrada", siteBrowserScan: false, validatorEnabled: true, minFollowers: 10000, validatorDelaySec: 8, reuseDays: 30, geocoderProvider: "photon", geocoderUrl: "", tileUrl: "", tileAttribution: "© OSM",
};
const counters = { found: 10, processed: 4, approved: 3, discarded: 1, duplicates: 0, outOfArea: 2, errors: 0, newLeads: 4 };
const job = { id: 7, name: "Clínicas no Recife", status: "executando", progress: 0.4, tasksDone: 1, tasksTotal: 3, tasksError: 0, counters, elapsedMs: 1000, createdAt: 1, config: {} };
const lead = { id: 1, name: "Clínica Aurora", phone: "(81) 3333-0000", address: "Rua A, 1", city: "Recife", state: "PE", niche: "Clínica", website: "", instagram: "", followers: -1, collectedAt: 1, status: "novo", tags: [], notes: "", approved: true, mapsUrl: "", hasGeo: false, lat: 0, lng: 0 };

beforeEach(() => {
  vi.resetAllMocks();
  api.Bootstrap.mockResolvedValue({
    version: "t", os: "linux", dataDir: "/d", settings, columns: [{ key: "name", label: "Nome" }, { key: "phone", label: "Telefone" }, { key: "city", label: "Cidade" }],
    progress: { extractions: [], workers: [] }, nicheSets: [], niches: [{ id: 1, name: "Clínicas", keywords: ["consultório"], custom: false }],
  } as never);
  api.Dashboard.mockResolvedValue({ leads: 0, running: 0 } as never);
  api.PreviewPlan.mockImplementation(async (c) =>
    ({ regions: c.regions.map(() => ({ areaKm2: 78.5, cells: [{ lat: 0, lng: 0 }] })), terms: c.niches.flatMap((n) => [n.name, ...n.keywords]), searches: c.regions.length * c.niches.length, searchMinutes: 5, secondsPerCompany: 6, problem: c.regions.length ? (c.niches.length ? "" : "escolha ao menos um nicho") : "marque ao menos uma região" }) as never,
  );
  api.Extractions.mockResolvedValue([]);
  api.Leads.mockResolvedValue({ items: [lead], total: 1, page: 0 } as never);
  api.LeadFacets.mockResolvedValue({ niches: ["Clínica"], cities: ["Recife"], regions: [], tags: [] } as never);
  api.DuplicatePairs.mockResolvedValue([]);
  api.ExtractionTasks.mockResolvedValue([]);
  api.ExtractionLogs.mockResolvedValue([]);
});

const open = async (page: string) => {
  render(<Root />);
  fireEvent.click(await screen.findByRole("button", { name: page }));
};

it("monta uma extração a partir da busca e a inicia", async () => {
  api.SuggestPlaces.mockResolvedValue([{ label: "Recife, PE", city: "Recife", state: "PE", country: "Brasil", lat: -8.05, lng: -34.9, source: "municipio" }] as never);
  api.StartExtraction.mockResolvedValue(7);
  await open("Nova extração");
  expect(await screen.findByText("Marque ao menos uma região.")).toBeTruthy();

  fireEvent.change(screen.getByRole("combobox"), { target: { value: "recife" } });
  fireEvent.click(await screen.findByRole("option", { name: /Recife, PE/ }));
  const radius = screen.getByLabelText("Raio de Recife, PE em quilômetros");
  expect((radius as HTMLInputElement).value).toBe("5");
  fireEvent.change(radius, { target: { value: "12.5" } });

  fireEvent.focus(screen.getByLabelText("Adicionar nicho"));
  fireEvent.click(screen.getByRole("checkbox", { name: "Clínicas" }));
  fireEvent.click(within(screen.getByRole("group", { name: "Telefone" })).getByText("Com"));

  const start = screen.getByRole("button", { name: "Iniciar extração" });
  await waitFor(() => expect((start as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(start);
  await waitFor(() => expect(api.StartExtraction).toHaveBeenCalled());
  expect(api.StartExtraction.mock.calls[0][0]).toMatchObject({
    regions: [{ name: "Recife, PE", city: "Recife", lat: -8.05, lng: -34.9, radiusKm: 12.5 }],
    niches: [{ name: "Clínicas", keywords: ["consultório"] }],
    criteria: { phone: "sim" },
  });
  expect(await screen.findByRole("heading", { name: "Extrações" })).toBeTruthy();
});

it("mostra o progresso em tempo real e controla a extração", async () => {
  api.Extractions.mockResolvedValue([job] as never);
  await open("Extrações");
  expect(await screen.findByRole("heading", { name: job.name })).toBeTruthy();
  act(() => emit("progress", { extractions: [{ ...job, progress: 0.75 }], workers: [{ id: 1, extractionId: 7, state: "lendo", term: "clínica", region: "Recife", company: "Clínica Aurora", niche: "Clínicas", attempt: 1 }] }));
  expect((await screen.findAllByText("75%")).length).toBeGreaterThan(0);
  expect(screen.getByText("Clínica Aurora")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Pausar" }));
  await waitFor(() => expect(api.PauseExtraction).toHaveBeenCalledWith(7));

  fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));
  expect(api.CancelExtraction).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Cancelar extração" }));
  await waitFor(() => expect(api.CancelExtraction).toHaveBeenCalledWith(7));
});

it("filtra, seleciona e altera leads pelo backend", async () => {
  await open("Leads");
  expect(await screen.findByText("Clínica Aurora")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Filtros" }));
  fireEvent.change(screen.getByLabelText("Telefone"), { target: { value: "sim" } });
  await waitFor(() => expect(api.Leads).toHaveBeenLastCalledWith(expect.objectContaining({ phone: "sim", page: 0 })));
  fireEvent.click(screen.getByRole("button", { name: "Ver resultados" }));

  fireEvent.click(await screen.findByRole("checkbox", { name: "Selecionar Clínica Aurora" }));
  fireEvent.change(screen.getByLabelText("Mudar status das selecionadas"), { target: { value: "contatado" } });
  await waitFor(() => expect(api.SetLeadStatus).toHaveBeenCalledWith([1], "contatado"));
});

it("exporta com as colunas e o formato escolhidos", async () => {
  api.Export.mockResolvedValue({ path: "/tmp/a.xlsx", rows: 1 } as never);
  api.OpenExportDir.mockResolvedValue(undefined as never);
  await open("Leads");
  fireEvent.click(await screen.findByRole("button", { name: "Exportar" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.click(dialog.getByText("Excel"));
  fireEvent.click(dialog.getByRole("checkbox", { name: "Cidade" }));
  fireEvent.click(dialog.getByRole("button", { name: "Descer Nome" }));
  const go = await dialog.findByRole("button", { name: "Exportar 1 lead" });
  await waitFor(() => expect((go as HTMLButtonElement).disabled).toBe(false));
  fireEvent.click(go);
  await waitFor(() => expect(api.Export).toHaveBeenCalledWith(expect.objectContaining({ format: "xlsx", dir: "/tmp", columns: ["phone", "name", "city"] })));
});

it("mostra os erros do backend sem perder a tela", async () => {
  api.DetectBrowsers.mockResolvedValue([]);
  api.SaveSettings.mockRejectedValue("a pasta de resultados não existe");
  await open("Configurações");
  fireEvent.change(await screen.findByLabelText("Pasta padrão dos resultados"), { target: { value: "/nada" } });
  fireEvent.click(screen.getByRole("button", { name: "Salvar configurações" }));
  expect((await screen.findByRole("alert")).textContent).toBe("A pasta de resultados não existe");
  expect((screen.getByLabelText("Pasta padrão dos resultados") as HTMLInputElement).value).toBe("/nada");
});
