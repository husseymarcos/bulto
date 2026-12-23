import { Tooltip } from './Tooltip';
import { Check, ChevronDown, LoaderCircle, Search } from 'lucide-react';
import {
    Children,
    isValidElement,
    useEffect,
    useId,
    useLayoutEffect,
    useRef,
    useState,
    type ChangeEvent,
    type FocusEvent,
    type ButtonHTMLAttributes,
    type InputHTMLAttributes,
    type ReactNode,
    type Ref,
    type SelectHTMLAttributes,
    type TextareaHTMLAttributes,
} from 'react';
import { createPortal } from 'react-dom';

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
        <Tooltip content={label}>
            <button
                type="button"
                aria-label={label}
                aria-pressed={active || undefined}
                className={`grid size-8 cursor-pointer place-items-center rounded-lg transition disabled:cursor-default disabled:opacity-40 [&>svg]:size-4 ${focus} ${
                    active ? 'gloss-raised text-white' : 'text-neutral-400 hover:bg-white/5 hover:text-white'
                } ${className}`}
                {...props}
            >
                {children}
            </button>
        </Tooltip>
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

/** A status said in plain text, for lists where a box per row would look like something to tap. */
export function StatusText({ tone, children }: { tone: Tone; children: ReactNode }) {
    return (
        <span
            className={`inline-flex items-center gap-1.5 text-xs whitespace-nowrap ${tone === 'muted' ? 'text-neutral-500' : 'text-neutral-300'}`}
        >
            <StatusDot tone={tone} />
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

export function QuoteStatusText({ status }: { status: QuoteStatus }) {
    const { tone, label } = quoteStatuses[status];
    return <StatusText tone={tone}>{label}</StatusText>;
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
    fill = false,
}: {
    label: string;
    options: { value: T; label: string; count?: number }[];
    value: T;
    onChange: (value: T) => void;
    /** Equal, taller segments across the full width, for forms used on a phone. */
    fill?: boolean;
}) {
    return (
        <div
            role="group"
            aria-label={label}
            className={`gloss-inset gap-0.5 rounded-[10px] p-[3px] ${fill ? 'flex' : 'inline-flex'}`}
        >
            {options.map((option) => {
                const on = option.value === value;
                return (
                    <button
                        key={option.value}
                        type="button"
                        aria-pressed={on}
                        onClick={() => onChange(option.value)}
                        className={`inline-flex cursor-pointer items-center gap-2 rounded-[7px] text-sm transition ${focus} ${
                            fill ? 'h-10 flex-1 justify-center px-1 whitespace-nowrap lg:h-8' : 'h-7 px-3'
                        } ${on ? 'gloss-raised text-white' : 'text-neutral-400 hover:text-neutral-100'}`}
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

type SelectOption = { value: string; label: ReactNode; text: string; disabled: boolean };

function optionText(node: ReactNode): string {
    if (typeof node === 'string' || typeof node === 'number') return String(node);
    if (Array.isArray(node)) return node.map(optionText).join('');
    if (isValidElement(node)) return optionText((node.props as { children?: ReactNode }).children);
    return '';
}

const useIsoLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect;

function fold(text: string) {
    return text.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase('es-AR');
}

export function Select({
    className = '',
    children,
    value,
    defaultValue,
    onChange,
    name,
    id,
    disabled = false,
    required = false,
    ...props
}: SelectHTMLAttributes<HTMLSelectElement>) {
    const options: SelectOption[] = Children.toArray(children)
        .filter(isValidElement)
        .map((child) => {
            const option = child.props as { value?: string | number; disabled?: boolean; children?: ReactNode };
            const text = optionText(option.children);
            return {
                value: option.value !== undefined ? String(option.value) : text,
                label: option.children,
                text,
                disabled: option.disabled ?? false,
            };
        });

    const controlled = value !== undefined;
    const [internal, setInternal] = useState(() =>
        defaultValue !== undefined ? String(defaultValue) : (options[0]?.value ?? ''),
    );
    const current = controlled ? String(value) : internal;
    const selectedIndex = options.findIndex((option) => option.value === current);

    const [open, setOpen] = useState(false);
    const [active, setActive] = useState(-1);
    const [placed, setPlaced] = useState<{
        top: number;
        left: number;
        minWidth: number;
        maxWidth: number;
        maxHeight: number;
    } | null>(null);
    const root = useRef<HTMLSpanElement>(null);
    const list = useRef<HTMLDivElement>(null);
    const typeahead = useRef({ buffer: '', timer: undefined as ReturnType<typeof setTimeout> | undefined });
    const baseId = useId().replace(/:/g, '');
    const listboxId = `${id ?? baseId}-listbox`;
    const optionId = (index: number) => `${listboxId}-option-${index}`;

    const enabled = options.map((option, index) => (option.disabled ? -1 : index)).filter((index) => index >= 0);

    function step(from: number, direction: 1 | -1) {
        if (enabled.length === 0) return from;
        if (from < 0) return direction > 0 ? enabled[0] : enabled[enabled.length - 1];
        const position = enabled.indexOf(from);
        const next = position === -1 ? 0 : (position + direction + enabled.length) % enabled.length;
        return enabled[next];
    }

    function openWith(index: number) {
        setActive(index >= 0 ? index : step(-1, 1));
        setOpen(true);
    }

    function choose(next: string) {
        if (!controlled) setInternal(next);
        if (onChange && next !== current) {
            onChange({
                target: { value: next, name },
                currentTarget: { value: next, name },
            } as unknown as ChangeEvent<HTMLSelectElement>);
        }
    }

    function close(commit: boolean) {
        if (open && commit && active >= 0 && options[active] && !options[active].disabled)
            choose(options[active].value);
        setOpen(false);
    }

    function type(text: string) {
        const state = typeahead.current;
        clearTimeout(state.timer);
        state.buffer += fold(text);
        state.timer = setTimeout(() => (state.buffer = ''), 500);
        const start = (open ? active : selectedIndex) + 1;
        for (let offset = 0; offset < options.length; offset++) {
            const index = (start + offset) % options.length;
            const option = options[index];
            if (option && !option.disabled && fold(option.text).startsWith(state.buffer)) {
                if (open) setActive(index);
                else choose(option.value);
                return;
            }
        }
    }

    useIsoLayoutEffect(() => {
        if (!open) {
            setPlaced(null);
            return;
        }
        const position = () => {
            const trigger = root.current;
            const menu = list.current;
            if (!trigger || !menu) return;
            const rect = trigger.getBoundingClientRect();
            const vw = window.innerWidth;
            const vh = window.innerHeight;
            if (rect.bottom < 0 || rect.top > vh) {
                setOpen(false);
                return;
            }
            const gap = 6;
            const margin = 8;
            const maxMenuHeight = 256;
            const spaceBelow = vh - rect.bottom - gap - margin;
            const spaceAbove = rect.top - gap - margin;
            const naturalHeight = menu.scrollHeight;
            const openUp = spaceBelow < Math.min(naturalHeight, maxMenuHeight) && spaceAbove > spaceBelow;
            const maxHeight = Math.max(Math.min(maxMenuHeight, openUp ? spaceAbove : spaceBelow), 0);
            const height = Math.min(naturalHeight, maxHeight);
            const top = Math.max(margin, openUp ? rect.top - gap - height : rect.bottom + gap);
            const maxWidth = Math.max(vw - margin * 2, 0);
            const minWidth = Math.min(rect.width, maxWidth);
            const menuWidth = Math.min(Math.max(menu.offsetWidth, minWidth), maxWidth);
            const left = Math.min(Math.max(rect.left, margin), Math.max(margin, vw - margin - menuWidth));
            setPlaced({ top, left, minWidth, maxWidth, maxHeight });
        };

        position();
        const onScroll = (event: Event) => {
            if (list.current && (event.target === list.current || list.current.contains(event.target as Node))) return;
            position();
        };
        window.addEventListener('scroll', onScroll, true);
        window.addEventListener('resize', position);
        return () => {
            window.removeEventListener('scroll', onScroll, true);
            window.removeEventListener('resize', position);
        };
    }, [open, options.length]);

    useEffect(() => {
        if (!open || !placed) return;
        const element = list.current;
        const row = element?.children[active] as HTMLElement | undefined;
        if (!element || !row) return;
        if (row.offsetTop < element.scrollTop) element.scrollTop = row.offsetTop;
        else if (row.offsetTop + row.offsetHeight > element.scrollTop + element.clientHeight)
            element.scrollTop = row.offsetTop + row.offsetHeight - element.clientHeight;
    }, [open, placed, active]);

    useEffect(() => {
        if (!open) return;
        const onPointerDown = (event: PointerEvent) => {
            const target = event.target as Node;
            if (!root.current?.contains(target) && !list.current?.contains(target)) setOpen(false);
        };
        document.addEventListener('pointerdown', onPointerDown);
        return () => document.removeEventListener('pointerdown', onPointerDown);
    }, [open]);

    useEffect(() => () => clearTimeout(typeahead.current.timer), []);

    return (
        <span ref={root} className={`relative inline-flex ${className}`}>
            {name !== undefined && <input type="hidden" name={name} value={current} disabled={disabled || undefined} />}
            <button
                type="button"
                role="combobox"
                aria-haspopup="listbox"
                aria-expanded={open}
                aria-controls={listboxId}
                aria-activedescendant={open && active >= 0 ? optionId(active) : undefined}
                aria-label={props['aria-label']}
                aria-describedby={props['aria-describedby']}
                aria-invalid={props['aria-invalid']}
                aria-required={required || undefined}
                id={id}
                disabled={disabled}
                onBlur={
                    props.onBlur
                        ? (event) => props.onBlur?.(event as unknown as FocusEvent<HTMLSelectElement>)
                        : undefined
                }
                onFocus={
                    props.onFocus
                        ? (event) => props.onFocus?.(event as unknown as FocusEvent<HTMLSelectElement>)
                        : undefined
                }
                onKeyDown={(event) => {
                    if (disabled) return;
                    switch (event.key) {
                        case 'ArrowDown':
                            event.preventDefault();
                            if (open) setActive((value_) => step(value_, 1));
                            else openWith(selectedIndex);
                            break;
                        case 'ArrowUp':
                            event.preventDefault();
                            if (open) setActive((value_) => step(value_, -1));
                            else openWith(selectedIndex >= 0 ? selectedIndex : step(-1, -1));
                            break;
                        case 'Home':
                            if (open && enabled.length > 0) {
                                event.preventDefault();
                                setActive(enabled[0]);
                            }
                            break;
                        case 'End':
                            if (open && enabled.length > 0) {
                                event.preventDefault();
                                setActive(enabled[enabled.length - 1]);
                            }
                            break;
                        case 'Enter':
                        case ' ':
                            event.preventDefault();
                            if (open) close(true);
                            else openWith(selectedIndex);
                            break;
                        case 'Escape':
                            if (open) {
                                event.preventDefault();
                                setOpen(false);
                            }
                            break;
                        case 'Tab':
                            if (open) setOpen(false);
                            break;
                        default:
                            if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey)
                                type(event.key);
                    }
                }}
                onClick={() => {
                    if (!disabled) {
                        if (open) setOpen(false);
                        else openWith(selectedIndex);
                    }
                }}
                className={`flex h-9 w-full cursor-pointer items-center justify-between gap-2 pr-3 pl-3 text-left focus:outline-none disabled:cursor-default disabled:text-neutral-600 ${field} ${open ? 'shadow-[inset_0_0_0_1px_var(--color-emerald-400)]' : ''}`}
            >
                <span className="min-w-0 truncate">{options[selectedIndex]?.label ?? ''}</span>
                <ChevronDown
                    className={`size-4 shrink-0 text-neutral-500 transition-transform ${open ? 'rotate-180' : ''}`}
                    aria-hidden
                />
            </button>
            {open &&
                options.length > 0 &&
                typeof document !== 'undefined' &&
                createPortal(
                    <div
                        ref={list}
                        id={listboxId}
                        role="listbox"
                        className={`gloss-raised fixed z-50 overflow-y-auto rounded-lg bg-neutral-900 p-1 text-sm ${
                            placed ? '' : 'invisible'
                        }`}
                        style={
                            placed
                                ? {
                                      top: placed.top,
                                      left: placed.left,
                                      minWidth: placed.minWidth,
                                      maxWidth: placed.maxWidth,
                                      maxHeight: placed.maxHeight,
                                  }
                                : { top: -9999, left: -9999 }
                        }
                    >
                        {options.map((option, index) => {
                            const selected = index === selectedIndex;
                            return (
                                <div
                                    key={`${option.value}-${index}`}
                                    id={optionId(index)}
                                    role="option"
                                    aria-selected={selected}
                                    aria-disabled={option.disabled || undefined}
                                    onMouseEnter={() => {
                                        if (!option.disabled) setActive(index);
                                    }}
                                    onMouseDown={(event) => event.preventDefault()}
                                    onClick={() => {
                                        if (option.disabled) return;
                                        choose(option.value);
                                        setOpen(false);
                                    }}
                                    className={`flex cursor-pointer items-center gap-2 rounded-md px-2.5 py-1.5 ${
                                        option.disabled ? 'cursor-default text-neutral-600' : 'text-neutral-100'
                                    } ${index === active && !option.disabled ? 'bg-white/10' : ''}`}
                                >
                                    <span className="w-4 shrink-0">
                                        {selected && <Check className="size-4 text-emerald-400" aria-hidden />}
                                    </span>
                                    <span className="min-w-0 truncate">{option.label}</span>
                                </div>
                            );
                        })}
                    </div>,
                    root.current?.closest('dialog') ?? document.body,
                )}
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

export function Textarea({
    className = '',
    ...props
}: TextareaHTMLAttributes<HTMLTextAreaElement> & { ref?: Ref<HTMLTextAreaElement> }) {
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
