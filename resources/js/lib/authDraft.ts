export type AuthField = 'company' | 'name' | 'email' | 'password';

const KEY = 'bulto.auth';

/** Answers survive a tab the phone killed in the background. The password is never stored. */
export function readDraft(): Partial<Record<AuthField, string>> {
    try {
        const draft: unknown = JSON.parse(sessionStorage.getItem(KEY) ?? '{}');
        return draft && typeof draft === 'object' ? draft : {};
    } catch {
        return {};
    }
}

export function saveDraft(values: Partial<Record<AuthField, string>>) {
    try {
        const { company, name, email } = { ...readDraft(), ...values };
        sessionStorage.setItem(KEY, JSON.stringify({ company, name, email }));
    } catch {
        // Storage can be full or disabled; the form still works.
    }
}

export function clearDraft() {
    try {
        sessionStorage.removeItem(KEY);
    } catch {
        // Nothing was stored.
    }
}

export function checkAnswer(field: AuthField, value: string, newPassword: boolean): string | undefined {
    if (field === 'password') {
        if (!value) return 'Escribí tu contraseña.';
        return newPassword && value.length < 8 ? 'Usá 8 caracteres o más.' : undefined;
    }
    if (!value.trim()) {
        return {
            company: 'Escribí el nombre de tu empresa.',
            name: 'Escribí tu nombre.',
            email: 'Escribí tu email.',
        }[field];
    }
    if (field === 'email' && !/^\S+@\S+\.\S+$/.test(value.trim())) return 'Revisá el email, parece incompleto.';
}

/** Where to open the form: the step in the URL, unless an earlier answer is still missing. */
export function openingStep(
    fields: readonly AuthField[],
    hash: string,
    values: Partial<Record<AuthField, string>>,
): number {
    const asked = fields.indexOf(hash.replace('#', '') as AuthField);
    const missing = fields.findIndex((field) => checkAnswer(field, values[field] ?? '', true));
    return Math.max(0, Math.min(asked, missing === -1 ? fields.length - 1 : missing));
}
