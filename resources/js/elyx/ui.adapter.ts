// Elyx adapter for SegmentedControl's options (components/ui.tsx). Set the
// control's `value` to one of the options' values to choose the selected one.

type SegmentOption = { value: string; label: string; count?: number };

/**
 * The segments the app shows: the order filter of Admin/Quotes (values `new`,
 * `contacted`, `closed`, `all`) or the currency of Onboarding/Company (`ARS`, `USD`).
 */
export function segmentOptions({
    scenario = 'order-filter',
    counts = true,
}: {
    scenario?: 'order-filter' | 'currency';
    /** Shows the number of orders beside each filter. */
    counts?: boolean;
} = {}): SegmentOption[] {
    if (scenario === 'currency') {
        return [
            { value: 'ARS', label: 'ARS' },
            { value: 'USD', label: 'USD' },
        ];
    }
    return [
        { value: 'new', label: 'Nuevos', count: counts ? 8 : undefined },
        { value: 'contacted', label: 'Contactados', count: counts ? 23 : undefined },
        { value: 'closed', label: 'Cerrados', count: counts ? 43 : undefined },
        { value: 'all', label: 'Todos' },
    ];
}
