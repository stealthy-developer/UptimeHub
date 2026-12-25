import { Languages } from 'lucide-react';
import { languages, type Language } from '@/lib/languages';

// LanguageChoice is at the end of the pages that visitors see
export default function LanguageChoice({ language, label, choose }: { language: Language; label: string; choose?: (language: Language) => void }) {
    if (!choose) return null;
    return (
        <label className="inline-flex items-center gap-2 text-sm text-slate-400">
            <Languages className="w-4 h-4" aria-hidden />
            <span className="sr-only">{label}</span>
            <select value={language} onChange={(e) => choose(e.target.value as Language)} className="bg-slate-800 border border-slate-700 rounded-lg px-2 py-1 text-slate-200 focus:outline-none focus:border-brand-500">
                {Object.entries(languages).map(([code, name]) => <option key={code} value={code} lang={code === 'zh' ? 'zh-Hans' : code}>{name}</option>)}
            </select>
        </label>
    );
}
