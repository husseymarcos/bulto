import { expect, test } from 'vitest';
import { importErrorText } from './importErrors';

test('words importer messages in Spanish and passes unknown ones through', () => {
    expect(importErrorText('name is required')).toBe('falta el nombre.');
    expect(importErrorText('missing required column "name"')).toBe('Falta la columna "nombre".');
    expect(importErrorText('price "abc": not a number')).toContain('"abc" no es válido');
    expect(importErrorText('The file field must be a file of type: csv, xlsx.')).toBe('Subí un archivo .xlsx o .csv.');
    expect(importErrorText('something new')).toBe('something new');
});
