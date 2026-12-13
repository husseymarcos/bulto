import mark from '../../images/bulto-mark.webp';
import dragon from '../../images/dragon-flight.webp';
import './Logo.css';

export function Logo({ className }: { className: string }) {
    return <img src={mark} alt="" aria-hidden="true" className={`shrink-0 object-contain ${className}`} />;
}

// Animated dragon mascot preserved for brand surfaces (empty states, errors, editorial accents).
// Trace the 627px artwork in place. Both wings overlap the shoulder throughout the beat.
export function Dragon({ className }: { className: string }) {
    return (
        <svg aria-hidden="true" viewBox="0 0 627 510" className={`dragon shrink-0 ${className}`}>
            <g className="dragon-flight">
                <Wing
                    side="far"
                    joint={277}
                    outline="path('M190 252 Q270 117 397 89 Q342 125 333 169 Q259 230 246 309 L186 338 Q224 290 190 252Z')"
                />
                <image
                    href={dragon}
                    width="627"
                    height="627"
                    clipPath="path('M26 344 Q48 310 96 298 Q142 294 157 276 Q146 301 101 309 Q129 311 148 303 Q139 315 123 319 Q173 334 202 322 L226 319 L300 316 Q357 314 426 344 C566 397 650 302 544 290 C653 277 619 412 401 368 L363 361 Q369 384 399 396 L410 413 L388 404 L392 414 Q362 408 352 391 Q330 385 317 368 L267 374 L287 394 L298 404 L281 402 L286 409 Q264 410 253 393 Q228 389 219 370 Q189 373 171 358 Q120 345 64 356 Q31 358 26 344Z')"
                />
                <Wing
                    side="near"
                    joint={320}
                    outline="path('M181 331 Q225 335 226 263 Q339 142 492 134 Q389 171 386 260 Q336 262 326 313 Q296 296 266 345 L217 354Z')"
                />
            </g>
        </svg>
    );
}

// Shear around the vertical joint so the tip can trail the stroke without pulling away.
function Wing({ side, joint, outline }: { side: 'near' | 'far'; joint: number; outline: string }) {
    const artwork = <image href={dragon} width="627" height="627" clipPath={outline} />;

    return (
        <g className={`dragon-${side}`}>
            <g clipPath={`inset(0 ${627 - joint - 2}px 0 0)`}>{artwork}</g>
            <g className="dragon-tip" style={{ transformOrigin: `${joint}px 0` }}>
                <g clipPath={`inset(0 0 0 ${joint - 2}px)`}>{artwork}</g>
            </g>
        </g>
    );
}
