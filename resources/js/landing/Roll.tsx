const digits = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9];

/** A number whose digits roll to the new value. Keys count from the right so units stay units. */
export function Roll({ value, delay = 0 }: { value: string; delay?: number }) {
    const chars = value.split('');
    return (
        <span className="landing-roll">
            <span className="sr-only">{value}</span>
            <span aria-hidden className="inline-flex">
                {chars.map((char, i) =>
                    /\d/.test(char) ? (
                        <span key={chars.length - i} className="landing-roll-window">
                            <span
                                className="landing-roll-strip"
                                style={{
                                    transform: `translateY(-${Number(char) * 10}%)`,
                                    transitionDelay: `${delay}ms`,
                                }}
                            >
                                {digits.map((d) => (
                                    <span key={d}>{d}</span>
                                ))}
                            </span>
                        </span>
                    ) : (
                        <span key={`s${chars.length - i}`} className="whitespace-pre">
                            {char}
                        </span>
                    ),
                )}
            </span>
        </span>
    );
}
