import { Ellipsis } from 'lucide-react';
import { useEffect, useId, useState, type ReactNode } from 'react';
import { WhatsAppIcon } from './Catalog';
import { Button, TextInput, buttonClass } from './ui';

/** WhatsApp is the one button in sight; copying, and whatever `children` adds, waits behind "Más opciones". */
export function ShareButtons({ token, title, children }: { token: string; title: string; children?: ReactNode }) {
    const moreId = useId();
    const [showMore, setShowMore] = useState(false);
    const [origin, setOrigin] = useState('');
    const [copied, setCopied] = useState(false);
    const [showUrl, setShowUrl] = useState(false);
    useEffect(() => setOrigin(window.location.origin), []);
    const url = `${origin}/c/${token}`;
    const copy = async () => {
        const absolute = `${window.location.origin}/c/${token}`;
        try {
            await navigator.clipboard.writeText(absolute);
            setCopied(true);
        } catch {
            setCopied(false);
            setShowUrl(true);
        }
    };
    const touch = 'whitespace-nowrap max-lg:h-11! max-lg:px-2.5!';
    const copyButton = (
        <Button variant="secondary" type="button" className={touch} onClick={copy}>
            {copied ? '¡Copiado!' : 'Copiar link'}
        </Button>
    );
    const whatsApp = (
        <a
            className={`${buttonClass('secondary')} ${touch} max-sm:flex-1`}
            href={`https://wa.me/?text=${encodeURIComponent(`${title}: ${url}`)}`}
            target="_blank"
            rel="noreferrer"
        >
            <WhatsAppIcon className="size-4" />
            Compartir por WhatsApp
        </a>
    );
    const address = showUrl && (
        <TextInput
            readOnly
            value={url}
            aria-label="Link del catálogo"
            onFocus={(event) => event.currentTarget.select()}
        />
    );
    return (
        <div className="grid gap-3">
            <div className="flex items-center gap-2">
                {whatsApp}
                <Button
                    variant="ghost"
                    className="max-lg:size-11! max-lg:px-0!"
                    aria-label={`Más opciones de ${title}`}
                    aria-expanded={showMore}
                    aria-controls={moreId}
                    onClick={() => setShowMore((value) => !value)}
                >
                    <Ellipsis className="size-5" aria-hidden />
                </Button>
            </div>
            {showMore && (
                <div id={moreId} className="flex flex-wrap items-start gap-2">
                    {copyButton}
                    {children}
                    {address}
                </div>
            )}
        </div>
    );
}
