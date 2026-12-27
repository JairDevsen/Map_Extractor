import { useEffect, useId, useRef, useState, type ButtonHTMLAttributes, type KeyboardEvent, type ReactNode } from "react";
import { ChevronDown, CircleAlert, Info, Loader, Search, X } from "lucide-react";
import type { Tone } from "../lib/labels";

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: string; busy?: boolean; icon?: ReactNode };

/** Botão que mostra o andamento quando onClick devolve uma Promise. */
export function Button({ variant = "", busy, icon, children, onClick, disabled, className = "", ...rest }: ButtonProps) {
  const [pending, setPending] = useState(false);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => void (alive.current = false);
  }, []);
  const working = busy || pending;
  return (
    <button
      type="button"
      {...rest}
      className={`btn ${variant} ${className}`}
      disabled={disabled || working}
      aria-busy={working || undefined}
      onClick={async (e) => {
        const r = onClick?.(e) as unknown;
        if (r instanceof Promise) {
          setPending(true);
          await r.finally(() => alive.current && setPending(false));
        }
      }}
    >
      {working ? <Loader size={16} className="spin" /> : icon}
      {children}
    </button>
  );
}

export function IconButton({ label, children, ...rest }: ButtonProps & { label: string }) {
  return <Button {...rest} variant={`ghost icon ${rest.variant ?? ""}`} aria-label={label} title={label} icon={children} />;
}

export function Field({ label, hint, children, className = "" }: { label: string; hint?: ReactNode; children: (id: string) => ReactNode; className?: string }) {
  const id = useId();
  return (
    <div className={`field ${className}`}>
      <label className="label" htmlFor={id}>
        {label}
      </label>
      {children(id)}
      {hint && <span className="hint">{hint}</span>}
    </div>
  );
}

export function Check({ label, hint, checked, onChange, disabled }: { label: ReactNode; hint?: ReactNode; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return (
    <label className="check">
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      <span>
        {label}
        {hint && <span className="hint">{hint}</span>}
      </span>
    </label>
  );
}

export function Segmented<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: [T, string][]; onChange: (v: T) => void }) {
  return (
    <div className="segmented" role="group" aria-label={label}>
      {options.map(([v, text]) => (
        <button type="button" key={v} aria-pressed={v === value} onClick={() => onChange(v)}>
          {text}
        </button>
      ))}
    </div>
  );
}

/** Campo numérico que só confirma valores válidos ao sair ou apertar Enter. */
export function NumberInput({ id, value, onChange, min, max, step, label }: { id?: string; value: number; onChange: (n: number) => void; min: number; max: number; step?: number; label?: string }) {
  const [text, setText] = useState(String(value));
  useEffect(() => setText(String(value)), [value]);
  const commit = () => {
    const n = Number(text);
    if (text.trim() === "" || Number.isNaN(n)) return setText(String(value));
    const ok = Math.min(max, Math.max(min, n));
    setText(String(ok));
    if (ok !== value) onChange(ok);
  };
  return (
    <input
      id={id}
      className="input num"
      type="number"
      aria-label={label}
      value={text}
      min={min}
      max={max}
      step={step}
      onChange={(e) => {
        setText(e.target.value);
        const n = e.target.valueAsNumber;
        if (n >= min && n <= max) onChange(n);
      }}
      onBlur={commit}
      onKeyDown={(e) => e.key === "Enter" && commit()}
    />
  );
}

export function TagInput({ id, value, onChange, placeholder }: { id?: string; value: string[]; onChange: (v: string[]) => void; placeholder: string }) {
  const [text, setText] = useState("");
  const add = (raw: string) => {
    const fresh = raw
      .split(",")
      .map((t) => t.trim())
      .filter((t) => t && !value.some((v) => v.toLowerCase() === t.toLowerCase()));
    if (fresh.length) onChange([...value, ...new Set(fresh)]);
    setText("");
  };
  return (
    <div className="tags tag-input">
      {value.map((t) => (
        <span className="tag" key={t}>
          <span className="truncate">{t}</span>
          <button type="button" aria-label={`Remover ${t}`} onClick={() => onChange(value.filter((x) => x !== t))}>
            <X size={12} />
          </button>
        </span>
      ))}
      <input
        id={id}
        style={{ outline: "none" }}
        value={text}
        placeholder={value.length ? "" : placeholder}
        onChange={(e) => (e.target.value.includes(",") ? add(e.target.value) : setText(e.target.value))}
        onBlur={() => add(text)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            add(text);
          } else if (e.key === "Backspace" && !text && value.length) onChange(value.slice(0, -1));
        }}
      />
    </div>
  );
}

/** Fecha quando o usuário clica fora ou aperta Esc. */
export function useDismiss(open: boolean, close: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const click = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && close();
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault(); // não fecha também o diálogo em volta
      close();
    };
    document.addEventListener("mousedown", click);
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("mousedown", click);
      document.removeEventListener("keydown", key, true);
    };
  }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  return ref;
}

export function MultiSelect({ label, options, value, onChange, text = (v) => v }: { label: string; options: string[]; value: string[]; onChange: (v: string[]) => void; text?: (v: string) => string }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const ref = useDismiss(open, () => setOpen(false));
  const shown = options.filter((o) => text(o).toLowerCase().includes(query.toLowerCase()));
  const summary = value.length === 0 ? "Todos" : value.length === 1 ? text(value[0]) : `${value.length} selecionados`;
  return (
    <div className="field">
      <span className="label">{label}</span>
      <div className="popover-anchor" ref={ref}>
        <button type="button" className="select row" aria-expanded={open} aria-label={`${label}: ${summary}`} onClick={() => setOpen(!open)}>
          <span className="grow truncate" style={{ textAlign: "left" }}>
            {summary}
          </span>
          <ChevronDown size={15} />
        </button>
        {open && (
          <div className="popover">
            {options.length > 8 && <input className="input" autoFocus placeholder="Filtrar opções" aria-label={`Filtrar ${label}`} value={query} onChange={(e) => setQuery(e.target.value)} />}
            {shown.map((o) => (
              <label className="option" key={o}>
                <input type="checkbox" checked={value.includes(o)} onChange={(e) => onChange(e.target.checked ? [...value, o] : value.filter((v) => v !== o))} />
                <span className="truncate">{text(o)}</span>
              </label>
            ))}
            {shown.length === 0 && <p className="muted option">Nenhuma opção</p>}
          </div>
        )}
      </div>
    </div>
  );
}

export function SearchBox({ value, onChange, placeholder, onKeyDown }: { value: string; onChange: (v: string) => void; placeholder: string; onKeyDown?: (e: KeyboardEvent) => void }) {
  return (
    <div className="with-icon grow">
      <Search size={16} />
      <input className="input" type="search" aria-label={placeholder} placeholder={placeholder} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={onKeyDown} />
    </div>
  );
}

/** Diálogo nativo: prende o foco e fecha com Esc sem código extra. */
export function Dialog({ title, kind = "modal", onClose, children, footer }: { title: ReactNode; kind?: string; onClose: () => void; children: ReactNode; footer?: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const el = ref.current;
    if (!el || el.open) return;
    el.showModal(); // o navegador foca o botão Fechar; o campo principal tem preferência
    el.querySelector<HTMLElement>("[data-autofocus]")?.focus();
  }, []);
  return (
    <dialog
      ref={ref}
      className={kind}
      aria-labelledby={id}
      onCancel={(e) => {
        if (e.target !== ref.current) return;
        e.preventDefault();
        onClose();
      }}
      onMouseDown={(e) => {
        if (e.target !== ref.current) return;
        const r = ref.current.getBoundingClientRect();
        if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) onClose();
      }}
    >
      <div className="dialog-head">
        <h2 id={id} className="selectable">
          {title}
        </h2>
        <IconButton label="Fechar" onClick={onClose}>
          <X size={17} />
        </IconButton>
      </div>
      <div className="dialog-body">{children}</div>
      {footer && <div className="dialog-foot">{footer}</div>}
    </dialog>
  );
}

export type Confirmation = { title: string; text: string; action: string; danger?: boolean; onConfirm: () => Promise<unknown> };

export function ConfirmDialog({ ask, onClose }: { ask: Confirmation; onClose: () => void }) {
  return (
    <Dialog
      title={ask.title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Voltar</Button>
          <Button variant={ask.danger ? "danger solid" : "primary"} onClick={() => ask.onConfirm().then(onClose)}>
            {ask.action}
          </Button>
        </>
      }
    >
      <p>{ask.text}</p>
    </Dialog>
  );
}

export function Badge({ tone, icon, children }: { tone: Tone; icon?: ReactNode; children: ReactNode }) {
  return (
    <span className={`badge ${tone}`}>
      {icon}
      {children}
    </span>
  );
}

export function Progress({ value, active, label }: { value: number; active?: boolean; label: string }) {
  const pct = Math.round(Math.min(1, value) * 100);
  return (
    <div className={`progress ${active ? "active" : ""}`} role="progressbar" aria-label={label} aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
      <div style={{ width: `${pct}%` }} />
    </div>
  );
}

export function Notice({ tone = "", children }: { tone?: "" | "warn" | "error"; children: ReactNode }) {
  return (
    <div className={`notice ${tone}`} role={tone === "error" ? "alert" : undefined}>
      {tone ? <CircleAlert size={16} /> : <Info size={16} />}
      <div className="grow">{children}</div>
    </div>
  );
}

export function Empty({ title, text, children }: { title: string; text: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <h2>{title}</h2>
      <p className="muted">{text}</p>
      {children}
    </div>
  );
}
