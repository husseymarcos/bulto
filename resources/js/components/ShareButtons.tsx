import { useEffect, useState } from 'react';
import { WhatsAppIcon } from './Catalog';
import { Button, TextInput, buttonClass } from './ui';

export function ShareButtons({ token, title }: { token: string; title: string }) {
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
    return (
        <span className="admin-actions">
            <Button variant="secondary" type="button" onClick={copy}>
                {copied ? '¡Copiado!' : 'Copiar link'}
            </Button>
            <a
                className={buttonClass('secondary')}
                href={`https://wa.me/?text=${encodeURIComponent(`${title}: ${url}`)}`}
                target="_blank"
                rel="noreferrer"
            >
                <WhatsAppIcon className="size-4" />
                Compartir por WhatsApp
            </a>
            {showUrl && (
                <TextInput
                    readOnly
                    value={url}
                    aria-label="Link del catálogo"
                    onFocus={(event) => event.currentTarget.select()}
                />
            )}
        </span>
    );
}
