// Changing several services at once

export type BulkField = 'group_name' | 'is_public' | 'check_interval' | 'timeout' | 'retries' | 'failure_threshold' | 'agent_id' | 'also_from';

export const bulkFields: { field: BulkField; label: string; min?: number; max?: number }[] = [
    { field: 'is_public', label: 'Status page' },
    { field: 'group_name', label: 'Group' },
    { field: 'check_interval', label: 'Check interval (s)', min: 5, max: 86400 },
    { field: 'timeout', label: 'Timeout (s)', min: 1, max: 300 },
    { field: 'retries', label: 'Retries', min: 1, max: 10 },
    { field: 'failure_threshold', label: 'Failure threshold', min: 1, max: 100 },
    { field: 'agent_id', label: 'Checked by' },
    { field: 'also_from', label: 'Also checked from' },
];

// bulkChange turns what was picked in the form into what the API takes. It is
// null while something is missing.
export function bulkChange(field: BulkField, value: string, places: string[] = []): Record<string, unknown> | null {
    if (field === 'also_from') return { also_from: places }; // none: only from their own agent
    const { min, max } = bulkFields.find((f) => f.field === field)!;
    if (field === 'group_name') return { group_name: value.trim() }; // empty takes them out of their group
    if (field === 'is_public') return { is_public: value === 'show' };
    if (!value) return null;
    if (min === undefined || max === undefined) return { [field]: value };
    const n = Number(value);
    return Number.isInteger(n) && n >= min && n <= max ? { [field]: n } : null;
}

export const countText = (n: number) => `${n} ${n === 1 ? 'service' : 'services'}`;
