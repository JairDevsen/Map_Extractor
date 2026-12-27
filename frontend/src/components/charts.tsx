import { useEffect, useRef, useState } from "react";
import type { domain } from "../lib/api";
import { number, percent, plural } from "../lib/format";

/** Barras horizontais de uma única medida, com o valor na ponta. */
export function BarList({ items, total, onPick }: { items: domain.NamedCount[]; total?: number; onPick?: (name: string) => void }) {
  const max = Math.max(1, total ?? 0, ...items.map((i) => i.count));
  return (
    <div className="bars">
      {items.map((i) => {
        const tip = total ? `${i.name}: ${number(i.count)} de ${number(total)} (${percent(i.count, total)})` : `${i.name}: ${plural(i.count, "lead", "leads")}`;
        const body = (
          <>
            <span className="bar" style={{ width: `calc((100% - 58px) * ${i.count / max})` }} />
            <span className="num">{total ? percent(i.count, total) : number(i.count)}</span>
          </>
        );
        return [
          <span className="name truncate" key={i.name + "n"} title={i.name}>
            {i.name}
          </span>,
          onPick ? (
            <button type="button" className="lane" key={i.name} title={tip} aria-label={`${tip}. Ver leads`} onClick={() => onPick(i.name)}>
              {body}
            </button>
          ) : (
            <span className="lane" key={i.name} title={tip}>
              {body}
            </span>
          ),
        ];
      })}
    </div>
  );
}

/** Escolhe divisões redondas para o eixo vertical. */
export function ticks(max: number): number[] {
  const raw = Math.max(1, max) / 4;
  const mag = Math.pow(10, Math.floor(Math.log10(raw)));
  const step = Math.max(1, [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw)!);
  const out = [0];
  while (out.at(-1)! < max || out.length < 2) out.push(out.at(-1)! + step);
  return out;
}

const shortDay = (iso: string) => `${iso.slice(8, 10)}/${iso.slice(5, 7)}`;

export function EvolutionChart({ data }: { data: domain.DayCount[] }) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(600);
  const [hover, setHover] = useState<number | null>(null);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const o = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    o.observe(el);
    return () => o.disconnect();
  }, []);

  const h = 210, left = 42, right = 14, top = 10, bottom = 26;
  const scale = ticks(Math.max(...data.map((d) => d.leads)));
  const yMax = scale.at(-1)!;
  const x = (i: number) => left + (i * (width - left - right)) / Math.max(1, data.length - 1);
  const y = (v: number) => top + (1 - v / yMax) * (h - top - bottom);
  const path = (key: "leads" | "approved") => data.map((d, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(d[key]).toFixed(1)}`).join("");
  const every = Math.ceil(data.length / Math.max(2, Math.floor((width - left) / 80)));
  const pick = (clientX: number) => {
    const r = box.current!.getBoundingClientRect();
    const i = Math.round(((clientX - r.left - left) / (width - left - right)) * (data.length - 1));
    setHover(Math.min(data.length - 1, Math.max(0, i)));
  };
  const total = data.reduce((s, d) => s + d.leads, 0);
  const at = hover === null ? undefined : data[hover];

  return (
    <div className="chart" ref={box}>
      <svg
        height={h}
        viewBox={`0 0 ${width} ${h}`}
        role="img"
        tabIndex={0}
        aria-label={`Evolução diária: ${plural(total, "lead coletado", "leads coletados")} em ${data.length} dias. Use as setas para percorrer.`}
        onMouseMove={(e) => pick(e.clientX)}
        onMouseLeave={() => setHover(null)}
        onBlur={() => setHover(null)}
        onKeyDown={(e) => {
          const move = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
          if (move) setHover((v) => Math.min(data.length - 1, Math.max(0, (v ?? data.length - 1) + (v === null ? 0 : move))));
        }}
      >
        {scale.map((t) => (
          <g key={t}>
            <line x1={left} x2={width - right} y1={y(t)} y2={y(t)} stroke="var(--line)" />
            <text x={left - 8} y={y(t) + 4} textAnchor="end">
              {number(t)}
            </text>
          </g>
        ))}
        {data.map(
          (d, i) =>
            (data.length - 1 - i) % every === 0 && (
              <text key={d.day} x={x(i)} y={h - 6} textAnchor={i === data.length - 1 ? "end" : "middle"}>
                {shortDay(d.day)}
              </text>
            ),
        )}
        <path d={`${path("leads")}L${x(data.length - 1)},${y(0)}L${x(0)},${y(0)}Z`} fill="var(--series-1)" opacity="0.1" />
        <path d={path("leads")} fill="none" stroke="var(--series-1)" strokeWidth="2" strokeLinejoin="round" />
        <path d={path("approved")} fill="none" stroke="var(--series-2)" strokeWidth="2" strokeLinejoin="round" />
        {at && hover !== null && (
          <g>
            <line x1={x(hover)} x2={x(hover)} y1={top} y2={h - bottom} stroke="var(--line-strong)" />
            <circle cx={x(hover)} cy={y(at.leads)} r="4.5" fill="var(--series-1)" stroke="var(--surface)" strokeWidth="2" />
            <circle cx={x(hover)} cy={y(at.approved)} r="4.5" fill="var(--series-2)" stroke="var(--surface)" strokeWidth="2" />
          </g>
        )}
      </svg>
      {at && hover !== null && (
        <div className="chart-tip num" style={x(hover) > width / 2 ? { right: width - x(hover) + 12 } : { left: x(hover) + 12 }}>
          <strong>{shortDay(at.day)}</strong>
          <div>{plural(at.leads, "coletado", "coletados")}</div>
          <div>{plural(at.approved, "aprovado", "aprovados")}</div>
        </div>
      )}
      <details>
        <summary className="muted small">Ver em tabela</summary>
        <div className="table-wrap" style={{ maxHeight: 220 }}>
          <table>
            <thead>
              <tr>
                <th>Dia</th>
                <th className="right">Coletados</th>
                <th className="right">Aprovados</th>
              </tr>
            </thead>
            <tbody>
              {data.toReversed().map((d) => (
                <tr key={d.day}>
                  <td>{shortDay(d.day)}</td>
                  <td className="right num">{number(d.leads)}</td>
                  <td className="right num">{number(d.approved)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}
