'use client';

import { useState } from 'react';
import { Check, Copy } from 'lucide-react';

// A text to copy, such as a key that is shown only once
export default function CopyField({ label, value }: { label: string; value: string }) {
    const [copied, setCopied] = useState(false);
    const copy = async () => {
        // Browsers only allow this over https and on localhost
        try {
            await navigator.clipboard.writeText(value);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch {
            prompt(`Copy the ${label.toLowerCase()}:`, value);
        }
    };
    return (
        <div>
            <p className="text-xs text-slate-400 mb-1">{label}</p>
            <div className="flex items-center gap-2">
                <code className="flex-1 min-w-0 overflow-x-auto whitespace-nowrap bg-slate-900/70 border border-slate-700/50 rounded-lg px-3 py-2 text-xs text-slate-200">{value}</code>
                <button type="button" onClick={copy} className="p-2 text-slate-400 hover:text-white hover:bg-slate-700/50 rounded-lg" aria-label={`Copy the ${label.toLowerCase()}`}>
                    {copied ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4" />}
                </button>
            </div>
        </div>
    );
}
