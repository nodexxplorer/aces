import { useEffect, useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Building2, CheckCircle2, Loader2, Save } from 'lucide-react';
import apiClient, { unwrap } from '../../api/client';
import { useNotification } from '../../hooks/useNotification';
import { getErrorMessage } from '../../utils/errors';

interface BankInfo {
  name: string;
  code: string;
}

interface SubaccountInfo {
  subaccountCode: string | null;
  bankCode: string | null;
  bankName: string | null;
  accountNumber: string | null;
  accountName: string | null;
  configured: boolean;
}

export default function PaystackSubaccountCard() {
  const { success, error: notifyError } = useNotification();
  const queryClient = useQueryClient();

  const { data: subaccount, isLoading } = useQuery<SubaccountInfo>({
    queryKey: ['paystack-subaccount'],
    queryFn: async () => {
      const res = await apiClient.get('/payments/subaccount');
      return unwrap<SubaccountInfo>(res);
    },
    staleTime: 60_000,
  });

  const { data: banksData } = useQuery<{ banks: BankInfo[] }>({
    queryKey: ['paystack-banks'],
    queryFn: async () => {
      const res = await apiClient.get('/payments/banks');
      return unwrap<{ banks: BankInfo[] }>(res);
    },
    staleTime: 10 * 60_000,
  });

  const banks = banksData?.banks ?? [];
  const [businessName, setBusinessName] = useState('');
  const [bankCode, setBankCode] = useState('');
  const [accountNumber, setAccountNumber] = useState('');
  const [primaryEmail, setPrimaryEmail] = useState('');
  const [resolvedName, setResolvedName] = useState('');
  const [resolving, setResolving] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!subaccount) return;
    setBusinessName(subaccount.accountName || '');
    setBankCode(subaccount.bankCode || '');
    setAccountNumber(subaccount.accountNumber || '');
  }, [subaccount]);

  const selectedBank = banks.find((b) => b.code === bankCode);

  const handleResolve = async () => {
    if (accountNumber.length !== 10 || !bankCode) return;
    try {
      setResolving(true);
      const res = await apiClient.post('/payments/resolve-account', {
        accountNumber,
        bankCode,
      });
      const data = unwrap<{ account_name: string }>(res);
      setResolvedName(data.account_name);
      if (!businessName) setBusinessName(data.account_name);
      success('Account Verified', `Resolved: ${data.account_name}`);
    } catch (err) {
      setResolvedName('');
      notifyError('Verification Failed', getErrorMessage(err, 'Could not resolve bank account'));
    } finally {
      setResolving(false);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    try {
      setSaving(true);
      const payload = {
        businessName: businessName.trim(),
        settlementBank: bankCode,
        bankName: selectedBank?.name || subaccount?.bankName || bankCode,
        accountNumber: accountNumber.trim(),
        primaryContactEmail: primaryEmail.trim(),
      };
      if (subaccount?.subaccountCode) {
        await apiClient.put('/payments/subaccount', payload);
        success('Subaccount Updated', 'Fee subaccount bank details updated on Paystack.');
      } else {
        await apiClient.post('/payments/subaccount', payload);
        success('Subaccount Connected', 'Fee subaccount created and linked to this department.');
      }
      await queryClient.invalidateQueries({ queryKey: ['paystack-subaccount'] });
    } catch (err) {
      notifyError('Save Failed', getErrorMessage(err, 'Could not save Paystack subaccount'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      onSubmit={handleSubmit}
      className="rounded-2xl border border-slate-200/90 dark:border-slate-800/90 bg-white dark:bg-[#131722] p-6 shadow-sm space-y-4"
    >
      <div className="flex items-start justify-between gap-3 pb-4 border-b border-slate-100 dark:border-slate-800/80">
        <div>
          <h3 className="text-base font-bold text-slate-900 dark:text-white flex items-center gap-2">
            <Building2 className="w-4 h-4 text-blue-600" />
            Fee Payout Subaccount (Paystack)
          </h3>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            Routes the ₦200 / ₦300 platform fee to this Paystack subaccount while keeping dues in the main account.
          </p>
        </div>

        {subaccount?.configured && (
          <span className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-[11px] font-semibold bg-emerald-500/15 text-emerald-600 dark:text-emerald-400">
            <CheckCircle2 className="w-3.5 h-3.5" /> {subaccount.subaccountCode}
          </span>
        )}
      </div>

      {isLoading ? (
        <div className="py-6 flex justify-center">
          <Loader2 className="w-5 h-5 animate-spin text-blue-500" />
        </div>
      ) : (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">Bank</label>
              <select
                required
                value={bankCode}
                onChange={(e) => setBankCode(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              >
                <option value="">Select bank...</option>
                {banks.map((b) => (
                  <option key={b.code} value={b.code}>
                    {b.name}
                  </option>
                ))}
              </select>
            </div>

            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                Account Number (10 digits)
              </label>
              <div className="flex gap-2">
                <input
                  type="text"
                  required
                  maxLength={10}
                  minLength={10}
                  value={accountNumber}
                  onChange={(e) => setAccountNumber(e.target.value.replace(/\D/g, ''))}
                  placeholder="0123456789"
                  className="flex-1 px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
                <button
                  type="button"
                  disabled={resolving || accountNumber.length !== 10 || !bankCode}
                  onClick={handleResolve}
                  className="px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 text-xs font-semibold text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50"
                >
                  {resolving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : 'Verify'}
                </button>
              </div>
              {resolvedName && (
                <p className="text-[11px] text-emerald-600 dark:text-emerald-400 mt-1 font-medium">{resolvedName}</p>
              )}
            </div>

            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                Account / Business Name
              </label>
              <input
                type="text"
                required
                value={businessName}
                onChange={(e) => setBusinessName(e.target.value)}
                placeholder="Account holder name"
                className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1.5">
                Contact Email
              </label>
              <input
                type="email"
                required={!subaccount?.configured}
                value={primaryEmail}
                onChange={(e) => setPrimaryEmail(e.target.value)}
                placeholder="finance@aces.zone"
                className="w-full px-3.5 py-2.5 rounded-xl text-xs sm:text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
            </div>
          </div>

          <div className="pt-2">
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold shadow-xs disabled:opacity-60"
            >
              {saving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
              <span>{subaccount?.configured ? 'Update Subaccount' : 'Connect Subaccount'}</span>
            </button>
          </div>
        </>
      )}
    </form>
  );
}
