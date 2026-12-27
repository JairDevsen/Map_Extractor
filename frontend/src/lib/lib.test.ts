import { describe, expect, it } from "vitest";
import { errorText } from "./api";
import { fromConfig, radiusToSlider, sliderToRadius } from "./draft";
import { duration, hostOf, instaUser, minutes, parseDecimal, plural } from "./format";
import { activeFilters, emptyFilter } from "./labels";

describe("formatação", () => {
  it("usa o padrão brasileiro", () => {
    expect(plural(1, "lead", "leads")).toBe("1 lead");
    expect(plural(12500, "lead", "leads")).toBe("12.500 leads");
    expect(parseDecimal(" 12,5 ")).toBe(12.5);
  });
  it("descreve durações", () => {
    expect(duration(45_900)).toBe("45 s");
    expect(duration(725_000)).toBe("12 min 5 s");
    expect(duration(12_000_000)).toBe("3 h 20 min");
    expect(minutes(0)).toBe("1 min");
    expect(minutes(90)).toBe("1,5 h");
    expect(minutes(60 * 72)).toBe("3 dias");
  });
  it("encurta endereços", () => {
    expect(hostOf("https://www.clinica.com.br/contato")).toBe("clinica.com.br");
    expect(hostOf("sem protocolo")).toBe("sem protocolo");
    expect(instaUser("https://www.instagram.com/clinica/")).toBe("@clinica");
  });
  it("apresenta cada erro do backend", () => expect(errorText("raio inválido\nnenhum nicho")).toBe("Raio inválido. Nenhum nicho"));
});

describe("raio", () => {
  it("cobre os limites e volta ao mesmo valor", () => {
    expect(sliderToRadius(0)).toBe(0.5);
    expect(sliderToRadius(1000)).toBe(100);
    for (const km of [0.5, 1, 5, 10, 25, 50, 100]) expect(sliderToRadius(Math.round(radiusToSlider(km)))).toBe(km);
  });
});

it("aceita configurações antigas com listas nulas", () => {
  const d = fromConfig({ name: "x", regions: null, niches: [{ id: 0, name: "Bar", keywords: null, custom: false }], excludeKeywords: null } as never);
  expect(d).toMatchObject({ name: "", regions: [], excludeKeywords: [], niches: [{ name: "Bar", keywords: [] }] });
});

describe("filtros ativos", () => {
  const f = { ...emptyFilter, niches: ["Clínica", "Hotel"], phone: "sim", website: "nao", extractionId: 3, minFollowers: 10000, instaStatus: "pendente" };
  const chips = activeFilters(f, (id) => `E${id}`);
  it("descreve cada um", () => expect(chips.map((c) => c.label)).toEqual(["Extração: E3", "Clínica", "Hotel", "Com telefone", "Sem website", "A partir de 10.000 seguidores", "Instagram não validado"]));
  it("remove só o escolhido", () => expect(chips[1].clear).toEqual({ niches: ["Hotel"] }));
  it("fica vazio sem filtros", () => expect(activeFilters(emptyFilter, String)).toEqual([]));
});
