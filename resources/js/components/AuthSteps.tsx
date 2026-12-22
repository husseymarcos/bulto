import { Link, useForm } from '@inertiajs/react';
import { ArrowLeft, Eye, EyeOff } from 'lucide-react';
import { useEffect, useRef, useState, type InputHTMLAttributes, type SyntheticEvent } from 'react';
import { flushSync } from 'react-dom';
import { checkAnswer, clearDraft, openingStep, readDraft, saveDraft, type AuthField } from '../lib/authDraft';
import { AuthLayout, authAction, authButton, authFocus, authHeadline } from './AuthLayout';

const inputs: Record<AuthField, InputHTMLAttributes<HTMLInputElement>> = {
    company: { autoComplete: 'organization', autoCapitalize: 'words', placeholder: 'Distribuidora Andina' },
    name: { autoComplete: 'name', autoCapitalize: 'words', placeholder: 'Ana Pérez' },
    email: {
        type: 'email',
        autoComplete: 'username',
        autoCapitalize: 'none',
        autoCorrect: 'off',
        spellCheck: false,
        placeholder: 'vos@empresa.com',
    },
    password: { autoCapitalize: 'none', autoCorrect: 'off', spellCheck: false },
};

export type AuthStep = { field: AuthField; question: string };

/** One question per screen. The whole form stays mounted, so the phone's keyboard stays up between questions. */
export function AuthSteps({
    title,
    action,
    submit,
    steps,
    newPassword = false,
    account,
    alert,
    swap,
}: {
    title: string;
    action: string;
    submit: string;
    steps: AuthStep[];
    newPassword?: boolean;
    /** The account an emailed reset link belongs to. */
    account?: string;
    alert?: string | null;
    swap: { href: string; label: string };
}) {
    const fields = steps.map(({ field }) => field);
    const form = useForm(() => ({ company: '', name: '', email: '', password: '', ...readDraft(), remember: true }));
    const [step, setStep] = useState(() =>
        typeof window === 'undefined' ? 0 : openingStep(fields, window.location.hash, form.data),
    );
    const [motion, setMotion] = useState('');
    const [shown, setShown] = useState(false);
    const [notice, setNotice] = useState(alert ?? '');
    const pushed = useRef(0);
    const refs = useRef<Partial<Record<AuthField, HTMLInputElement | null>>>({});
    const last = step === steps.length - 1;
    const returning = fields.includes('password') && !newPassword;

    // Focus has to move inside the tap that caused it, or iOS closes the keyboard.
    const show = (to: number) => {
        flushSync(() => {
            setMotion(to === step ? '' : to > step ? 'onboarding-step' : 'auth-step-back');
            setStep(to);
        });
        refs.current[fields[to]]?.focus();
    };

    // Android's back button returns to the previous question.
    const showRef = useRef(show);
    useEffect(() => {
        showRef.current = show;
    });
    useEffect(() => {
        const onPop = () => {
            pushed.current = Math.max(0, pushed.current - 1);
            showRef.current(Math.max(0, fields.indexOf(window.location.hash.slice(1) as AuthField)));
        };
        window.addEventListener('popstate', onPop);
        return () => window.removeEventListener('popstate', onPop);
        // The questions of a page never change.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    // A keyboard popping up over a page nobody read yet is worse than one tap.
    useEffect(() => {
        if (window.matchMedia('(pointer: fine)').matches) refs.current[fields[step]]?.focus();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, []);

    useEffect(() => {
        if (!form.processing) return;
        const slow = setTimeout(() => setNotice('La conexión está lenta. Seguimos intentando…'), 5000);
        return () => clearTimeout(slow);
    }, [form.processing]);

    const back = () => {
        if (pushed.current > 0) return window.history.back();
        window.history.replaceState(window.history.state, '', `#${fields[step - 1]}`);
        show(step - 1);
    };

    const next = (event: SyntheticEvent) => {
        event.preventDefault();
        if (form.processing) return;
        setNotice('');
        const field = fields[step];
        const problem = checkAnswer(field, form.data[field], newPassword);
        if (problem) {
            form.setError(field, problem);
            return refs.current[field]?.focus();
        }
        if (!last) {
            pushed.current += 1;
            window.history.pushState(null, '', `#${fields[step + 1]}`);
            return show(step + 1);
        }
        form.transform((data) => ({
            ...Object.fromEntries(fields.map((name) => [name, name === 'password' ? data[name] : data[name].trim()])),
            ...(returning && { remember: data.remember }),
        }));
        form.post(action, {
            preserveScroll: true,
            onSuccess: () => fields.includes('password') && clearDraft(),
            onError: (errors) => {
                if (returning) form.setData('password', '');
                const rejected = fields.findIndex((name) => errors[name]);
                if (rejected >= 0) show(rejected);
            },
            onNetworkError: () => {
                setNotice('No hay conexión. Lo que escribiste sigue acá: probá de nuevo.');
                return false;
            },
            onFinish: () => setNotice((text) => (text.startsWith('La conexión') ? '' : text)),
        });
    };

    return (
        <AuthLayout
            title={title}
            start={
                step > 0 ? (
                    <button type="button" onClick={back} aria-label="Volver" className={`-ml-2.5 p-2.5 ${authAction}`}>
                        <ArrowLeft className="size-6" aria-hidden />
                    </button>
                ) : undefined
            }
            end={
                <Link href={swap.href} className={authAction}>
                    {swap.label}
                </Link>
            }
        >
            <form onSubmit={next} noValidate>
                {/* Password managers save the new password under this account. */}
                {account && <input type="email" autoComplete="username" value={account} readOnly hidden />}
                {steps.map(({ field, question }, i) => {
                    const error = form.errors[field];
                    const secret = field === 'password';
                    return (
                        <div key={field} hidden={i !== step} className={motion}>
                            <h1 className={authHeadline}>
                                <label htmlFor={field}>{question}</label>
                            </h1>
                            {secret && (
                                <p className="mt-1 truncate text-[15px] text-neutral-400">
                                    {account ?? form.data.email}
                                </p>
                            )}
                            <div className="relative mt-2 sm:mt-8">
                                <input
                                    ref={(input) => {
                                        refs.current[field] = input;
                                    }}
                                    id={field}
                                    name={field}
                                    value={form.data[field]}
                                    onChange={(e) => {
                                        form.setData(field, e.target.value);
                                        form.clearErrors(field);
                                        if (!secret) saveDraft({ [field]: e.target.value });
                                    }}
                                    {...inputs[field]}
                                    {...(secret && {
                                        type: shown ? 'text' : 'password',
                                        autoComplete: newPassword ? 'new-password' : 'current-password',
                                    })}
                                    enterKeyHint={last ? 'go' : 'next'}
                                    aria-invalid={error ? true : undefined}
                                    aria-describedby={`${field}-note`}
                                    className={`h-13 w-full rounded-none border-b-2 border-neutral-500 bg-transparent text-xl text-white placeholder:text-neutral-500 focus:border-emerald-400 focus:outline-none aria-invalid:border-red-400 sm:h-16 sm:text-3xl ${secret ? 'pr-13' : ''}`}
                                />
                                {secret && (
                                    <button
                                        type="button"
                                        aria-label={shown ? 'Ocultar contraseña' : 'Mostrar contraseña'}
                                        // Keeps the focus, and the keyboard, on the field.
                                        onPointerDown={(e) => e.preventDefault()}
                                        onClick={() => setShown(!shown)}
                                        className={`absolute inset-y-0 right-0 grid w-12 cursor-pointer place-items-center text-neutral-400 hover:text-white ${authFocus}`}
                                    >
                                        {shown ? <EyeOff className="size-6" /> : <Eye className="size-6" />}
                                    </button>
                                )}
                            </div>
                            <p
                                id={`${field}-note`}
                                role="status"
                                className={`mt-1.5 min-h-6 text-[15px] ${error ? 'text-red-400' : 'text-neutral-400'}`}
                            >
                                {error ?? (secret && newPassword ? '8 caracteres o más.' : '')}
                                {error?.startsWith('Ya hay') && (
                                    <>
                                        {' '}
                                        <Link href="/login" className="font-semibold text-white underline">
                                            Ingresar
                                        </Link>
                                    </>
                                )}
                            </p>
                        </div>
                    );
                })}
                <button
                    aria-disabled={form.processing}
                    className={`gloss-light mt-2 text-neutral-950 sm:mt-6 ${authButton}`}
                >
                    {form.processing ? 'Un momento…' : last ? submit : 'Seguir'}
                </button>
                <p
                    role="status"
                    className={`mt-3 text-[15px] empty:hidden ${alert && notice === alert ? 'text-red-400' : 'text-neutral-300'}`}
                >
                    {notice}
                </p>
                {last && returning && (
                    <label className="mt-2 flex min-h-11 w-fit cursor-pointer items-center gap-3 text-[15px] text-neutral-300">
                        <input
                            type="checkbox"
                            checked={form.data.remember}
                            onChange={(e) => form.setData('remember', e.target.checked)}
                            className="size-5 accent-emerald-400"
                        />
                        Mantener la sesión iniciada
                    </label>
                )}
                {last && returning && (
                    <Link href="/forgot-password" className={`w-fit ${authAction}`}>
                        Olvidé mi contraseña
                    </Link>
                )}
            </form>
        </AuthLayout>
    );
}
