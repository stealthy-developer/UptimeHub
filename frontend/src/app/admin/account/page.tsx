'use client';

import { useState } from 'react';
import { changeMyPassword, apiErrorMessage } from '@/lib/api';
import { UserCog } from 'lucide-react';

export default function AccountPage() {
    const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
    const [saving, setSaving] = useState(false);

    const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const form = e.currentTarget;
        const data = new FormData(form);
        const current = String(data.get('current_password') || '');
        const next = String(data.get('new_password') || '');
        const confirm = String(data.get('confirm_password') || '');
        setMessage(null);
        if (next !== confirm) {
            setMessage({ ok: false, text: 'The new passwords don’t match.' });
            return;
        }
        setSaving(true);
        try {
            const res = await changeMyPassword(current, next);
            // The old token is no longer valid; keep this session signed in
            localStorage.setItem('uptimehub_token', res.data.token);
            form.reset();
            setMessage({ ok: true, text: 'Password changed. Your other sessions were signed out.' });
        } catch (err) {
            setMessage({ ok: false, text: apiErrorMessage(err, 'Could not change the password') });
        } finally {
            setSaving(false);
        }
    };

    return (
        <div className="space-y-6 animate-fade-in max-w-xl">
            <div>
                <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                    <UserCog className="w-7 h-7 text-brand-400" />
                    Account
                </h1>
                <p className="text-slate-400 mt-1">Change your password</p>
            </div>

            <div className="glass-card p-6">
                <form onSubmit={handleSubmit} className="space-y-4">
                    {message && (
                        <div className={`text-sm rounded-xl px-4 py-3 border ${message.ok
                            ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-400'
                            : 'bg-red-500/10 border-red-500/30 text-red-400'}`}>
                            {message.text}
                        </div>
                    )}
                    <div>
                        <label className="block text-sm font-medium text-slate-300 mb-1">Current password</label>
                        <input name="current_password" type="password" autoComplete="current-password" className="input-field" required />
                    </div>
                    <div>
                        <label className="block text-sm font-medium text-slate-300 mb-1">New password</label>
                        <input name="new_password" type="password" autoComplete="new-password" minLength={10} maxLength={72} className="input-field" required />
                        <p className="text-xs text-slate-500 mt-1">At least 10 characters.</p>
                    </div>
                    <div>
                        <label className="block text-sm font-medium text-slate-300 mb-1">Repeat new password</label>
                        <input name="confirm_password" type="password" autoComplete="new-password" minLength={10} maxLength={72} className="input-field" required />
                    </div>
                    <button type="submit" className="btn-primary" disabled={saving}>
                        {saving ? 'Saving...' : 'Change password'}
                    </button>
                </form>
            </div>
        </div>
    );
}
