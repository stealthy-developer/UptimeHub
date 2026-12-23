'use client';

import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { getUsers, createUser, updateUser, deleteUser, apiErrorMessage } from '@/lib/api';
import { useMe } from '@/lib/useMe';
import type { AdminUser, AdminRole } from '@/types';
import { Users, Plus, Trash2, X, KeyRound } from 'lucide-react';

export default function UsersPage() {
    const queryClient = useQueryClient();
    const [showForm, setShowForm] = useState(false);
    const [error, setError] = useState('');

    const { data: me } = useMe();

    const { data: users, isLoading } = useQuery<AdminUser[]>({
        queryKey: ['admin-users'],
        queryFn: () => getUsers().then((r) => r.data),
    });

    const refresh = () => queryClient.invalidateQueries({ queryKey: ['admin-users'] });
    const onError = (err: unknown) => setError(apiErrorMessage(err));

    const createMutation = useMutation({
        mutationFn: (data: Record<string, unknown>) => createUser(data),
        onSuccess: () => { refresh(); setShowForm(false); setError(''); },
        onError,
    });
    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: string; data: Record<string, unknown> }) => updateUser(id, data),
        onSuccess: () => { refresh(); setError(''); },
        onError,
    });
    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteUser(id),
        onSuccess: () => { refresh(); setError(''); },
        onError,
    });

    const handleCreate = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        createMutation.mutate({
            email: f.get('email'),
            name: f.get('name'),
            role: f.get('role'),
            password: f.get('password'),
        });
    };

    const resetPassword = (user: AdminUser) => {
        const password = prompt(`New password for ${user.email} (at least 10 characters). Their sessions will be signed out.`);
        if (password) updateMutation.mutate({ id: user.id, data: { password } });
    };

    return (
        <div className="space-y-6 animate-fade-in">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <Users className="w-7 h-7 text-brand-400" />
                        Users
                    </h1>
                    <p className="text-slate-400 mt-1">Admins can change everything; viewers can only look.</p>
                </div>
                <button onClick={() => setShowForm(!showForm)} className="btn-primary flex items-center gap-2">
                    <Plus className="w-4 h-4" />
                    Add User
                </button>
            </div>

            {error && (
                <div className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3">{error}</div>
            )}

            {showForm && (
                <div className="glass-card p-6 animate-slide-up">
                    <div className="flex items-center justify-between mb-4">
                        <h3 className="text-lg font-semibold text-white">New User</h3>
                        <button onClick={() => setShowForm(false)} className="text-slate-400 hover:text-white" aria-label="Close">
                            <X className="w-5 h-5" />
                        </button>
                    </div>
                    <form onSubmit={handleCreate} className="grid grid-cols-1 md:grid-cols-2 gap-4">
                        <div>
                            <label htmlFor="field-email" className="block text-sm font-medium text-slate-300 mb-1">Email</label>
                            <input id="field-email" name="email" type="email" className="input-field" required />
                        </div>
                        <div>
                            <label htmlFor="field-name" className="block text-sm font-medium text-slate-300 mb-1">Name</label>
                            <input id="field-name" name="name" className="input-field" />
                        </div>
                        <div>
                            <label htmlFor="field-role" className="block text-sm font-medium text-slate-300 mb-1">Role</label>
                            <select id="field-role" name="role" className="input-field appearance-none" defaultValue="viewer">
                                <option value="viewer">Viewer (read-only)</option>
                                <option value="admin">Admin</option>
                            </select>
                        </div>
                        <div>
                            <label htmlFor="field-password" className="block text-sm font-medium text-slate-300 mb-1">Password</label>
                            <input id="field-password" name="password" type="password" autoComplete="new-password" minLength={10} maxLength={72} className="input-field" required />
                        </div>
                        <div className="md:col-span-2">
                            <button type="submit" className="btn-primary" disabled={createMutation.isPending}>
                                {createMutation.isPending ? 'Creating...' : 'Create User'}
                            </button>
                        </div>
                    </form>
                </div>
            )}

            <div className="glass-card overflow-hidden">
                {isLoading ? (
                    <div className="p-8 text-center text-slate-400">Loading users...</div>
                ) : (
                    <table className="w-full">
                        <thead>
                            <tr className="border-b border-slate-700/50">
                                <th className="text-left py-4 px-3 sm:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">User</th>
                                <th className="text-left py-4 px-3 sm:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">Role</th>
                                <th className="text-right py-4 px-3 sm:px-6 text-xs font-semibold text-slate-400 uppercase tracking-wider">Actions</th>
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-700/30">
                            {users?.map((user) => {
                                const isMe = user.id === me?.id;
                                return (
                                    <tr key={user.id} className="hover:bg-slate-800/30 transition-colors">
                                        <td className="py-4 px-3 sm:px-6">
                                            <p className="font-medium text-white">{user.name || user.email}{isMe && <span className="text-xs text-slate-500 ml-2">(you)</span>}</p>
                                            <p className="text-xs text-slate-500 break-all">{user.email}</p>
                                            {user.sso && <p className="text-xs text-brand-400 mt-0.5">Single sign-on</p>}
                                        </td>
                                        <td className="py-4 px-3 sm:px-6">
                                            <select
                                                aria-label={`Role of ${user.email}`}
                                                className="input-field appearance-none py-1.5 w-28 sm:w-36"
                                                value={user.role}
                                                onChange={(e) => updateMutation.mutate({ id: user.id, data: { role: e.target.value as AdminRole } })}
                                            >
                                                <option value="admin">Admin</option>
                                                <option value="viewer">Viewer</option>
                                            </select>
                                        </td>
                                        <td className="py-4 px-3 sm:px-6 text-right whitespace-nowrap">
                                            <button
                                                onClick={() => resetPassword(user)}
                                                className="p-2 text-slate-400 hover:text-white hover:bg-slate-700/50 rounded-lg transition-colors"
                                                title="Set a new password"
                                            >
                                                <KeyRound className="w-4 h-4" />
                                            </button>
                                            {!isMe && (
                                                <button
                                                    onClick={() => { if (confirm(`Delete ${user.email}?`)) deleteMutation.mutate(user.id); }}
                                                    className="p-2 text-slate-400 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-colors"
                                                    title="Delete"
                                                >
                                                    <Trash2 className="w-4 h-4" />
                                                </button>
                                            )}
                                        </td>
                                    </tr>
                                );
                            })}
                        </tbody>
                    </table>
                )}
            </div>
        </div>
    );
}
