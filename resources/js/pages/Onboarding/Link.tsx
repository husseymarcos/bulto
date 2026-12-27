import { Link } from '@inertiajs/react';
import { ArrowRight, Check, Copy, MessageCircle } from '../../components/icons';
import { useEffect, useState } from 'react';
import { OnboardingActions, OnboardingLayout } from '../../components/OnboardingLayout';
import { Button, buttonClass } from '../../components/ui';

export default function LinkStep({
    workspace,
    url,
    product_name,
}: {
    workspace: { name: string };
    url: string;
    product_name: string;
}) {
    const [copied, setCopied] = useState(false);
    const display = url.replace(/^https?:\/\//, '');
    const message = `Hola! Te paso nuestro catálogo actualizado 👇 ${url}`;

    useEffect(() => {
        if (!copied) return;
        const timer = setTimeout(() => setCopied(false), 2000);
        return () => clearTimeout(timer);
    }, [copied]);

    return (
        <OnboardingLayout
            step={3}
            title="Tu catálogo está listo"
            subtitle="Compartilo por WhatsApp y empezá a recibir pedidos."
        >
            <div className="grid grid-cols-[minmax(0,1fr)] gap-6">
                <div className="gloss flex items-center gap-2 rounded-xl p-1.5 pl-4">
                    <span className="min-w-0 flex-1 truncate font-mono text-sm text-neutral-200">{display}</span>
                    <Button
                        size="sm"
                        icon={copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                        onClick={() => {
                            navigator.clipboard
                                ?.writeText(url)
                                .then(() => setCopied(true))
                                .catch(() => {});
                        }}
                    >
                        {copied ? 'Copiado' : 'Copiar'}
                    </Button>
                </div>
                <div>
                    <p className="mb-2 text-xs font-medium text-neutral-500">Así se ve en WhatsApp</p>
                    <div className="rounded-2xl [--color-white:#fff] bg-[#0b141a] p-4">
                        <div className="ml-auto max-w-[300px] rounded-xl rounded-tr-sm bg-[#005c4b] p-1 text-[13px] text-white shadow">
                            <div className="overflow-hidden rounded-lg bg-black/25">
                                <div className="flex h-28 items-center justify-center bg-gradient-to-br from-emerald-900 to-neutral-900">
                                    <img src="/icon-192.png" alt="" className="size-12 rounded-xl" />
                                </div>
                                <div className="px-2.5 py-2">
                                    <div className="font-semibold">{workspace.name} · Catálogo mayorista</div>
                                    <div className="text-white/60">
                                        {product_name} y más. Precios por unidad, caja y bulto.
                                    </div>
                                </div>
                            </div>
                            <p className="px-1.5 pt-1.5 pb-0.5 break-all">
                                Hola! Te paso nuestro catálogo actualizado 👇{' '}
                                <span className="text-[#53bdeb] underline">{display}</span>
                            </p>
                        </div>
                    </div>
                </div>
                <a
                    href={`https://wa.me/?text=${encodeURIComponent(message)}`}
                    target="_blank"
                    rel="noreferrer"
                    className={buttonClass('secondary')}
                >
                    <MessageCircle className="size-4" /> Enviar por WhatsApp
                </a>
            </div>
            <OnboardingActions back="/bienvenida/producto">
                <Link
                    href="/bienvenida/listo"
                    method="post"
                    data={{ next: 'dashboard' }}
                    as="button"
                    className={buttonClass('primary')}
                >
                    Ir a mi panel <ArrowRight className="size-4" />
                </Link>
            </OnboardingActions>
        </OnboardingLayout>
    );
}
