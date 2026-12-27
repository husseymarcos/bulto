import mark from '../../images/bulto-mark.svg';

export function Logo({ className }: { className: string }) {
    return <img src={mark} alt="" aria-hidden="true" className={`shrink-0 object-contain ${className}`} />;
}
