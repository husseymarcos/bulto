import { describe, expect, it } from 'vitest';
import { addDays, ago, formatDate, formatDateTime, fromDateTimeInput, toDateTimeInput, today } from './dates';

// 23:30 on the 23rd in Buenos Aires, already the 24th in UTC and in Madrid.
const lateEvening = '2026-12-24T02:30:00Z';

describe('business dates', () => {
    it('reads instants on the Argentine day', () => {
        expect(formatDate(lateEvening)).toBe('23/12/2026');
        expect(formatDateTime(lateEvening)).toBe('23/12/2026, 23:30');
        expect(today(Date.parse(lateEvening))).toBe('2026-12-23');
    });

    it('counts days across midnight, not in blocks of 24 hours', () => {
        expect(ago(lateEvening, Date.parse('2026-12-24T02:59:00Z'))).toBe('hoy');
        expect(ago(lateEvening, Date.parse('2026-12-24T03:01:00Z'))).toBe('ayer');
        expect(ago(lateEvening, Date.parse('2026-12-28T12:00:00Z'))).toBe('hace 5 días');
    });

    it('keeps an expiry through the form', () => {
        expect(toDateTimeInput(lateEvening)).toBe('2026-12-23T23:30');
        expect(fromDateTimeInput('2026-12-23T23:30')).toBe('2026-12-24T02:30:00.000Z');
        expect(toDateTimeInput(null)).toBe('');
        expect(fromDateTimeInput('')).toBeNull();
    });

    it('adds days across months', () => {
        expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
        expect(addDays('2026-03-01', -1)).toBe('2026-02-28');
    });
});
