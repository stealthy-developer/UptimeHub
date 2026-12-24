'use client';

import { useState } from 'react';
import type { Agent, DNSRecord, Service } from '@/types';
import { isOlder } from '@/lib/session';

const records: { record: DNSRecord; what: string; example: string }[] = [
    { record: 'A', what: 'IPv4 address', example: '203.0.113.7' },
    { record: 'AAAA', what: 'IPv6 address', example: '2001:db8::7' },
    { record: 'CNAME', what: 'other name', example: 'shop.example.net' },
    { record: 'MX', what: 'mail server', example: 'mail.example.com' },
    { record: 'NS', what: 'name server', example: 'ns1.example.net' },
    { record: 'TXT', what: 'text', example: 'v=spf1' },
];

/** The part of the service form about a DNS record. */
export default function DNSFields({ service, agents }: { service: Service | null; agents?: Agent[] }) {
    const [record, setRecord] = useState<DNSRecord>(service?.dns_record ?? 'A');
    const old = agents?.filter((a) => !a.built_in && isOlder(a.metadata?.version, '0.11.0')) ?? [];
    return (
        <>
            <div>
                <label htmlFor="field-dns-record" className="block text-sm font-medium text-slate-300 mb-1">Record</label>
                <select id="field-dns-record" name="dns_record" className="input-field appearance-none" value={record} onChange={(e) => setRecord(e.target.value as DNSRecord)}>
                    {records.map((r) => <option key={r.record} value={r.record}>{r.record} ({r.what})</option>)}
                </select>
            </div>
            <div>
                <label htmlFor="field-dns-text" className="block text-sm font-medium text-slate-300 mb-1">What it must say</label>
                <input id="field-dns-text" name="expect_text" className="input-field" maxLength={500}
                    placeholder={records.find((r) => r.record === record)!.example}
                    defaultValue={service?.type === 'dns' ? service.expect_text : ''} />
                <p className="text-xs text-slate-400 mt-1">
                    {record === 'TXT' ? 'One of the texts must have this in it.' : 'One of the records must be this.'} Empty: any will do.
                </p>
            </div>
            {old.length > 0 && (
                <p className="md:col-span-2 text-xs text-amber-400">
                    Agents before 0.11 can’t look up DNS records, and leave this service unknown. Upgrade {old.map((a) => a.name).join(', ')} first.
                </p>
            )}
        </>
    );
}
