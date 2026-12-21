import { useEffect, useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Loader2, Mail, Save, Server } from 'lucide-react';
import apiClient, { unwrap } from '../../api/client';
import { useNotification } from '../../hooks/useNotification';
import { getErrorMessage } from '../../utils/errors';

interface EmailSettings {
  contactEmail: string;
  smtpFrom: string;
  smtpHost: string;
  smtpPort: number;
  smtpUsername: string;
  hasSmtpPassword: boolean;
}

export default function DepartmentEmailSettingsCard() {
  const { success, error: notifyError } = useNotification();
  const queryClient = useQueryClient();

  const { data, isLoading } = useQuery<EmailSettings>({
    queryKey: ['tenant-email-settings'],
    queryFn: async () => {
      const res = await apiClient.get('/tenants/email-settings');
      return unwrap<EmailSettings>(res);
    },
    staleTime: 60_000,
  });

  const [contactEmail, setContactEmail] = useState('');
  const [smtpFrom, setSmtpFrom] = useState('');
  const [smtpHost, setSmtpHost] = useState('');
  const [smtpPort, setSmtpPort] = useState('');
  const [smtpUsername, setSmtpUsername] = useState('');
  const [smtpPassword, setSmtpPassword] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!data) return;
    setContactEmail(data.contactEmail || '');
    setSmtpFrom(data.smtpFrom || '');
    setSmtpHost(data.smtpHost || '');
    setSmtpPort(data.smtpPort ? String(data.smtpPort) : '');
    setSmtpUsername(data.smtpUsername || '');
  }, [data]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    try {
      setSaving(true);
      await apiClient.put('/tenants/email-settings', {
        contactEmail: contactEmail.trim(),
        smtpFrom: smtpFrom.trim(),
        smtpHost: smtpHost.trim(),
        smtpPort: smtpPort ? Number(smtpPort) : 0,
        smtpUsername: smtpUsername.trim(),
        ...(smtpPassword ? { smtpPassword } : {}),
      });
      setSmtpPassword('');
      success('Email Settings Saved', 'Department outgoing email settings have been updated.');
      await queryClient.invalidateQueries({ queryKey: ['tenant-email-settings'] });
    } catch (err) {
      notifyError('Save Failed', getErrorMessage(err, 'Could not update department email settings'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      onSubmit={handleSubmit}
      className="rounded-2xl border border-slate-200/90 dark:border-slate-800/90 bg-white dark:bg-[#131722] p-6 shadow-sm space-y-4"
    >
      <div className="pb-4 border-b border-slate-100 dark:border-slate-800/80">
        <h3 className="text-base font-bold text-slate-900 dark:text-white flex items-center gap-2">
          <Mail className="w-4 h-4 text-blue-600" />
          Department Email &amp; SMTP
        </h3>
        <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
          Configure this department&apos;s own outgoing sender address and optional SMTP account (e.g. a dedicated
          department Gmail + App Password) so emails show your department email instead of a shared address.
        </p>
      </div>

      {isLoading ? (
        <div className="py-6 flex justify-center">
          <Loader2 className="w-5 h-5 animate-spin text-blue-500" />
        </div>
      ) : (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                Department Contact Email
              </label>
              <input
                type="email"
                placeholder="e.g. cpe@uniuyo.edu.ng"
                value={contactEmail}
                onChange={(e) => setContactEmail(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                Sender From Address
              </label>
              <input
                type="email"
                placeholder="e.g. cpe.department@gmail.com"
                value={smtpFrom}
                onChange={(e) => setSmtpFrom(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
            </div>
          </div>

          <div className="pt-2 border-t border-slate-100 dark:border-slate-800/80 space-y-3">
            <p className="text-xs font-semibold text-slate-600 dark:text-slate-400 flex items-center gap-1.5">
              <Server className="w-3.5 h-3.5" />
              Optional Department SMTP Credentials (required if using Gmail per department)
            </p>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                  SMTP Host
                </label>
                <input
                  type="text"
                  placeholder="smtp.gmail.com"
                  value={smtpHost}
                  onChange={(e) => setSmtpHost(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                  SMTP Port
                </label>
                <input
                  type="number"
                  placeholder="587"
                  value={smtpPort}
                  onChange={(e) => setSmtpPort(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                  SMTP Username
                </label>
                <input
                  type="text"
                  placeholder="cpe.department@gmail.com"
                  value={smtpUsername}
                  onChange={(e) => setSmtpUsername(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                  SMTP Password / App Password
                </label>
                <input
                  type="password"
                  placeholder={
                    data?.hasSmtpPassword ? '•••••••• (saved — enter to replace)' : 'Enter SMTP / App password'
                  }
                  value={smtpPassword}
                  onChange={(e) => setSmtpPassword(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
              </div>
            </div>
          </div>

          <div className="pt-2">
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold shadow-xs disabled:opacity-60"
            >
              {saving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
              <span>Save Email Settings</span>
            </button>
          </div>
        </>
      )}
    </form>
  );
}
