// What the answer of a website has to look like, and what is sent to it

// headersFrom turns the rows of the form into what the API takes. The API
// never tells the value of a header, so one that is there already and was left
// empty is sent as null, which keeps it.
export function headersFrom(names: string[], values: string[], stored: string[] = []): { headers: Record<string, string | null>; missing?: string } {
    const headers: Record<string, string | null> = {};
    for (const [i, raw] of names.entries()) {
        const name = raw.trim();
        const value = values[i] ?? '';
        if (!name) {
            if (value) return { headers, missing: 'A header has a value but no name.' };
            continue; // an empty row
        }
        if (!value && !stored.includes(name)) return { headers, missing: `Enter a value for the header ${name}.` };
        headers[name] = value || null;
    }
    return { headers };
}

// repeatText says how often maintenance comes back
export function repeatText(repeats?: string): string {
    return { daily: 'every day', weekly: 'every week', monthly: 'every month' }[repeats ?? ''] ?? '';
}
