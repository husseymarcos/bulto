import dragon from '../../images/bulto-icon.webp';
import './Logo.css';

// Trace the original artwork in its 512px coordinates. The wings overlap the shoulders
// so the dashboard background never shows through the joints during a downstroke.
export function Logo({ className }: { className: string }) {
    return (
        <svg aria-hidden="true" viewBox="0 0 512 512" className={`dragon shrink-0 ${className}`}>
            <g className="dragon-flight">
                <image
                    href={dragon}
                    width="512"
                    height="512"
                    className="dragon-left"
                    clipPath="path('M13 218 Q93 171 211 232 L218 238 C196 251 222 280 269 296 L294 360 Q231 297 195 314 Q177 319 173 340 Q148 280 78 321 Q109 230 13 218Z')"
                />
                <image
                    href={dragon}
                    width="512"
                    height="512"
                    className="dragon-right"
                    clipPath="path('M291 270 C327 243 344 191 310 175 Q386 107 495 108 Q426 144 458 224 Q403 212 391 275 Q352 239 329 313 L310 320Z')"
                />
                <image
                    href={dragon}
                    width="512"
                    height="512"
                    clipPath="path('M211 37 C300 10 365 87 245 107 Q180 125 199 169 L215 177 L213 161 Q232 167 245 195 Q260 201 254 178 Q281 192 282 229 L292 235 L293 218 Q305 227 306 268 L331 315 L336 290 Q363 286 381 314 Q403 324 395 339 L389 329 Q394 341 383 348 Q383 329 375 332 L371 343 Q360 334 368 321 Q351 307 331 317 L345 340 L344 321 Q378 356 370 397 L372 421 Q369 440 357 430 L285 366 L306 373 L284 355 Q260 337 233 347 L251 368 Q277 370 269 391 L260 380 Q265 393 259 401 Q247 377 243 390 L247 398 Q230 395 233 375 Q175 342 222 327 L226 311 L257 311 Q250 267 221 236 L166 208 Q145 195 143 174 Q137 123 201 93 L196 102 L236 86 L229 92 C323 78 278 34 211 37Z')"
                />
            </g>
        </svg>
    );
}
