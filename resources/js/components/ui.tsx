import { ChevronDown, LoaderCircle, Search } from 'lucide-react';
import type {
    ButtonHTMLAttributes,
    InputHTMLAttributes,
    ReactNode,
    SelectHTMLAttributes,
    TextareaHTMLAttributes,
} from 'react';

// Bulto's UI primitives: near-monochrome glossy surfaces (.gloss* in app.css), Geist type,
// one emerald accent kept for what needs attention, red only for destructive actions.

const focus = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-400';

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger';

const variants: Record<Variant, string> = {
    primary: 'gloss-light text-neutral-950 hover:brightness-95',
    secondary: 'gloss-raised text-neutral-100 hover:brightness-125',
    ghost: 'text-neutral-400 hover:bg-white/5 hover:text-neutral-100',
    danger: 'gloss-raised text-red-400 hover:brightness-125',
};

const sizes = {
    md: 'h-9 gap-2 px-3.5 text-sm',
    sm: 'h-7 gap-1.5 px-2.5 text-xs',
};

/** Button styling for elements that must stay links (Inertia `Link`, `a`). */
export function buttonClass(variant: Variant = 'secondary', size: keyof typeof sizes = 'md') {
    return `inline-flex cursor-pointer items-center justify-center rounded-lg font-medium no-underline transition active:translate-y-px disabled:cursor-default disabled:opacity-40 disabled:active:translate-y-0 ${focus} ${variants[variant]} ${sizes[size]}`;
}

export function Button({
    variant = 'secondary',
    size = 'md',
    icon,
    loading = false,
    className = '',
    children,
    disabled,
    ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & {
    variant?: Variant;
    size?: keyof typeof sizes;
    icon?: ReactNode;
    loading?: boolean;
}) {
    return (
        <button
            type="button"
            disabled={disabled || loading}
            aria-busy={loading || undefined}
            className={`${buttonClass(variant, size)} ${className}`}
            {...props}
        >
            {loading ? <LoaderCircle className="size-4 animate-spin" aria-label="Cargando" /> : icon}
            {children}
        </button>
    );
}

export function IconButton({
    label,
    active = false,
    className = '',
    children,
    ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { label: string; active?: boolean }) {
    return (
        <button
            type="button"
            aria-label={label}
            title={label}
            aria-pressed={active || undefined}
            className={`grid size-8 cursor-pointer place-items-center rounded-lg transition disabled:cursor-default disabled:opacity-40 [&>svg]:size-4 ${focus} ${
                active ? 'gloss-raised text-white' : 'text-neutral-400 hover:bg-white/5 hover:text-white'
            } ${className}`}
            {...props}
        >
            {children}
        </button>
    );
}

// accent: needs attention; neutral: in progress; muted: done or inactive; danger: a problem.
export type Tone = 'accent' | 'neutral' | 'muted' | 'danger';

const dots: Record<Tone, string> = {
    accent: 'bg-emerald-400 shadow-[0_0_6px_var(--color-emerald-400)]',
    neutral: 'bg-neutral-200',
    muted: 'bg-neutral-600',
    danger: 'bg-red-400',
};

export function StatusDot({ tone = 'muted', label }: { tone?: Tone; label?: string }) {
    return (
        <span
            className={`inline-block size-1.5 shrink-0 rounded-full ${dots[tone]}`}
            role={label ? 'img' : undefined}
            aria-label={label}
            aria-hidden={label ? undefined : true}
        />
    );
}

export function Badge({ tone, children }: { tone?: Tone; children: ReactNode }) {
    return (
        <span className="gloss inline-flex h-6 items-center gap-1.5 rounded-md px-2 text-xs font-medium text-neutral-200">
            {tone && <StatusDot tone={tone} />}
            {children}
        </span>
    );
}

export type QuoteStatus = 'new' | 'contacted' | 'closed';

const quoteStatuses: Record<QuoteStatus, { tone: Tone; label: string }> = {
    new: { tone: 'accent', label: 'Nuevo' },
    contacted: { tone: 'neutral', label: 'Contactado' },
    closed: { tone: 'muted', label: 'Cerrado' },
};

export function QuoteStatusBadge({ status }: { status: QuoteStatus }) {
    const { tone, label } = quoteStatuses[status];
    return <Badge tone={tone}>{label}</Badge>;
}

export function Chip({ children }: { children: ReactNode }) {
    return (
        <span className="gloss-raised inline-flex h-6 items-center rounded-md px-2 text-xs font-medium text-neutral-100">
            {children}
        </span>
    );
}

export function Count({ value, max = 99 }: { value: number; max?: number }) {
    return (
        <span className="gloss inline-grid h-5 min-w-5 place-items-center rounded-md px-1 font-mono text-[11px] text-neutral-300 tabular-nums">
            {value > max ? `${max}+` : value}
        </span>
    );
}

export function Kbd({ children }: { children: ReactNode }) {
    return (
        <kbd className="gloss inline-grid h-5 min-w-5 place-items-center rounded-[5px] px-1.5 font-mono text-[11px] text-neutral-400">
            {children}
        </kbd>
    );
}

export function SegmentedControl<T extends string>({
    label,
    options,
    value,
    onChange,
}: {
    label: string;
    options: { value: T; label: string; count?: number }[];
    value: T;
    onChange: (value: T) => void;
}) {
    return (
        <div role="radiogroup" aria-label={label} className="gloss-inset inline-flex gap-0.5 rounded-[10px] p-[3px]">
            {options.map((option) => {
                const on = option.value === value;
                return (
                    <button
                        key={option.value}
                        type="button"
                        role="radio"
                        aria-checked={on}
                        onClick={() => onChange(option.value)}
                        className={`inline-flex h-7 cursor-pointer items-center gap-2 rounded-[7px] px-3 text-sm transition ${focus} ${
                            on ? 'gloss-raised text-white' : 'text-neutral-400 hover:text-neutral-100'
                        }`}
                    >
                        {option.label}
                        {option.count !== undefined && (
                            <span className="font-mono text-[11px] text-neutral-500 tabular-nums">{option.count}</span>
                        )}
                    </button>
                );
            })}
        </div>
    );
}

const field =
    'gloss-inset rounded-lg text-sm text-neutral-100 transition focus-within:shadow-[inset_0_0_0_1px_var(--color-emerald-400)]';

export function SearchInput({
    label,
    shortcut,
    className = '',
    ...props
}: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> & { label: string; shortcut?: string }) {
    return (
        <label className={`flex h-9 items-center gap-2 px-3 text-neutral-500 ${field} ${className}`}>
            <Search className="size-4 shrink-0" aria-hidden />
            <input
                type="search"
                aria-label={label}
                className="min-w-0 flex-1 bg-transparent text-neutral-100 placeholder:text-neutral-500 focus:outline-none"
                {...props}
            />
            {shortcut && <Kbd>{shortcut}</Kbd>}
        </label>
    );
}

export function Select({ className = '', children, ...props }: SelectHTMLAttributes<HTMLSelectElement>) {
    return (
        <span className={`relative inline-flex ${className}`}>
            <select
                className={`h-9 w-full cursor-pointer appearance-none pr-9 pl-3 focus:outline-none disabled:cursor-default disabled:text-neutral-600 ${field}`}
                {...props}
            >
                {children}
            </select>
            <ChevronDown
                className="pointer-events-none absolute top-1/2 right-3 size-4 -translate-y-1/2 text-neutral-500"
                aria-hidden
            />
        </span>
    );
}

export function TextInput({ className = '', ...props }: InputHTMLAttributes<HTMLInputElement>) {
    return (
        <input
            className={`h-9 w-full px-3 placeholder:text-neutral-600 focus:outline-none aria-invalid:shadow-[inset_0_0_0_1px_var(--color-red-400)] ${field} ${className}`}
            {...props}
        />
    );
}

export function Textarea({ className = '', ...props }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
    return (
        <textarea
            className={`min-h-24 w-full px-3 py-2 placeholder:text-neutral-600 focus:outline-none aria-invalid:shadow-[inset_0_0_0_1px_var(--color-red-400)] ${field} ${className}`}
            {...props}
        />
    );
}

export function Switch({
    label,
    checked,
    onChange,
    disabled,
}: {
    label: string;
    checked: boolean;
    onChange: (checked: boolean) => void;
    disabled?: boolean;
}) {
    return (
        <button
            type="button"
            role="switch"
            aria-checked={checked}
            aria-label={label}
            disabled={disabled}
            onClick={() => onChange(!checked)}
            className={`relative h-5 w-9 cursor-pointer rounded-full transition disabled:cursor-default disabled:opacity-40 ${focus} ${
                checked ? 'bg-emerald-400 shadow-[inset_0_1px_2px_rgb(0_0_0/0.25)]' : 'gloss-inset'
            }`}
        >
            <span
                className={`gloss-light absolute top-0.5 left-0.5 size-4 rounded-full transition-transform ${checked ? 'translate-x-4' : ''}`}
            />
        </button>
    );
}

export function Panel({ title, action, children }: { title?: string; action?: ReactNode; children: ReactNode }) {
    return (
        <section className="gloss grid min-w-0 gap-4 rounded-xl p-4 sm:p-5">
            {(title || action) && (
                <div className="flex items-center justify-between gap-4">
                    {title && <h2 className="text-sm font-medium text-white">{title}</h2>}
                    {action}
                </div>
            )}
            {children}
        </section>
    );
}
