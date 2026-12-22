import { describe, expect, it } from 'vitest';
import { checkAnswer, openingStep } from './authDraft';

const fields = ['company', 'name', 'email', 'password'] as const;

describe('openingStep', () => {
    const draft = { company: 'Andina', name: 'Ana', email: 'ana@example.com' };

    it('opens the step in the URL when everything before it is answered', () => {
        expect(openingStep(fields, '#password', draft)).toBe(3);
        expect(openingStep(fields, '#name', draft)).toBe(1);
    });

    it('stops at the first missing answer', () => {
        expect(openingStep(fields, '#password', { company: 'Andina' })).toBe(1);
        expect(openingStep(fields, '#password', {})).toBe(0);
    });

    it('starts at the beginning without a known step', () => {
        expect(openingStep(fields, '', draft)).toBe(0);
        expect(openingStep(fields, '#otra', draft)).toBe(0);
    });
});

describe('checkAnswer', () => {
    it('only asks for length on a new password', () => {
        expect(checkAnswer('password', 'corta', true)).toBeDefined();
        expect(checkAnswer('password', 'corta', false)).toBeUndefined();
    });

    it('ignores the space phone keyboards add after an email', () => {
        expect(checkAnswer('email', 'ana@example.com ', false)).toBeUndefined();
        expect(checkAnswer('email', 'ana@', false)).toBeDefined();
    });
});
