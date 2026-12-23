// Scheduled jobs, such as backups: services that report themselves

export const isJob = (service: { type: string }) => service.type === 'heartbeat';

export const units = [
    { name: 'minutes', seconds: 60 },
    { name: 'hours', seconds: 3600 },
    { name: 'days', seconds: 86400 },
] as const;

export interface Span {
    amount: number;
    unit: number; // seconds
}

// toSpan writes seconds as a number and the biggest unit that fits, for a form
export function toSpan(seconds: number): Span {
    const unit = [...units].reverse().find((u) => seconds >= u.seconds && seconds % u.seconds === 0) ?? units[0];
    return { amount: Math.max(1, Math.round(seconds / unit.seconds)), unit: unit.seconds };
}

// spanText is that in words: "day", "6 hours", "90 minutes"
export function spanText(seconds: number): string {
    const { amount, unit } = toSpan(seconds);
    const name = units.find((u) => u.seconds === unit)!.name;
    return amount === 1 ? name.slice(0, -1) : `${amount} ${name}`;
}

// lateText says how late a job may be, where "1 hour" reads better than "hour"
export function lateText(seconds: number): string {
    const text = spanText(seconds);
    return /^\d/.test(text) ? text : `1 ${text}`;
}

// crontabLine is an example of how a job reports. $? is the exit code of the
// command before it, so a run that fails says so.
export const crontabLine = (address: string) => `0 3 * * * /path/to/job.sh; curl -fsS -m 10 --retry 5 -o /dev/null ${address}/$?`;
