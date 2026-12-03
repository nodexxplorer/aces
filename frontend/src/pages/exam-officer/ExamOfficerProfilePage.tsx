import { useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  Camera,
  CheckCircle2,
  FileSignature,
  Loader2,
  Mail,
  Phone,
  Save,
  Shield,
  User as UserIcon,
} from 'lucide-react';
import { useAuth } from '../../hooks/useAuth';
import { useNotification } from '../../hooks/useNotification';
import { getMediaUrl } from '../../api/client';
import { updateBasicInfo, uploadProfilePhoto } from '../../api/profile-edit';
import { getCRFSignatureImageUrl, listCRFSignatureAssets } from '../../api/crf-signing';
import { formatDepartmentDisplayName } from '../../config/department';
import { tenantPath } from '../../config/departmentAdminPaths';
import { getErrorMessage } from '../../utils/errors';
import { getInitials } from '../../utils/formatters';
import ChangePasswordCard from '../../components/profile/ChangePasswordCard';
import DeleteAccountCard from '../../components/profile/DeleteAccountCard';

type TabKey = 'profile' | 'security';

export default function ExamOfficerProfilePage() {
  const { user, updateUser } = useAuth();
  const { success, error: notifyError } = useNotification();
  const [tab, setTab] = useState<TabKey>('profile');

  const [firstName, setFirstName] = useState(user?.firstName || '');
  const [lastName, setLastName] = useState(user?.lastName || '');
  const [phone, setPhone] = useState(user?.phone || '');
  const [saving, setSaving] = useState(false);
  const [uploadingPhoto, setUploadingPhoto] = useState(false);
  const photoInputRef = useRef<HTMLInputElement | null>(null);

  const urlCode = user?.tenant?.urlCode;
  const deptName = formatDepartmentDisplayName(user?.tenant?.name);

  const { data: assets = [] } = useQuery({
    queryKey: ['eo-profile-crf-assets'],
    queryFn: () => listCRFSignatureAssets().catch(() => []),
    staleTime: 60_000,
  });
  const examOfficerSig = assets.find((a) => a.kind === 'exam_officer') ?? null;

  const handlePhotoChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      setUploadingPhoto(true);
      const res = await uploadProfilePhoto(file);
      const avatarUrl = (res as any)?.avatar_url || (res as any)?.avatar || (res as any)?.url;
      if (avatarUrl) {
        updateUser({ avatar: avatarUrl });
      }
      success('Photo Updated', 'Your profile picture has been updated.');
    } catch (err) {
      notifyError('Upload Failed', getErrorMessage(err, 'Could not upload profile photo'));
    } finally {
      setUploadingPhoto(false);
    }
  };

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault();
    try {
      setSaving(true);
      await updateBasicInfo({
        firstName: firstName.trim(),
        lastName: lastName.trim(),
        phone: phone.trim() || undefined,
      });
      updateUser({
        firstName: firstName.trim(),
        lastName: lastName.trim(),
        fullName: `${firstName.trim()} ${lastName.trim()}`.trim(),
        phone: phone.trim() || undefined,
      });
      success('Profile Updated', 'Your Exam Officer details have been saved.');
    } catch (err) {
      notifyError('Save Failed', getErrorMessage(err, 'Could not save profile changes'));
    } finally {
      setSaving(false);
    }
  };

  const fullName = user?.fullName || `${user?.firstName || ''} ${user?.lastName || ''}`.trim() || 'Exam Officer';
  const avatarSrc = user?.avatar ? getMediaUrl(user.avatar) : null;

  return (
    <div className="max-w-5xl mx-auto space-y-6">
      {/* Header Banner */}
      <div className="p-6 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm flex flex-col sm:flex-row sm:items-center justify-between gap-5">
        <div className="flex items-center gap-4">
          <div className="relative">
            {avatarSrc ? (
              <img
                src={avatarSrc}
                alt={fullName}
                className="w-16 h-16 rounded-2xl object-cover border border-slate-200 dark:border-slate-700"
              />
            ) : (
              <div className="w-16 h-16 rounded-2xl bg-blue-600 text-white font-bold text-lg flex items-center justify-center">
                {getInitials(user?.firstName || fullName, user?.lastName || '')}
              </div>
            )}
            <input
              ref={photoInputRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="hidden"
              onChange={handlePhotoChange}
            />
            <button
              type="button"
              disabled={uploadingPhoto}
              onClick={() => photoInputRef.current?.click()}
              className="absolute -bottom-1.5 -right-1.5 w-7 h-7 rounded-full bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 shadow-sm hover:text-blue-600"
              title="Change photo"
            >
              {uploadingPhoto ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Camera className="w-3.5 h-3.5" />}
            </button>
          </div>

          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h1 className="text-xl font-bold text-slate-900 dark:text-white">{fullName}</h1>
              <span className="px-2.5 py-0.5 rounded-full text-[11px] font-semibold bg-rose-500/15 text-rose-600 dark:text-rose-400">
                Exam Officer
              </span>
            </div>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
              {deptName || 'Department'} · {user?.email}
            </p>
          </div>
        </div>

        <div className="flex items-center gap-2 self-start sm:self-center">
          <button
            type="button"
            onClick={() => setTab('profile')}
            className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl text-xs font-semibold transition-colors ${
              tab === 'profile'
                ? 'bg-blue-600 text-white'
                : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300'
            }`}
          >
            <UserIcon className="w-3.5 h-3.5" />
            <span>Profile</span>
          </button>
          <button
            type="button"
            onClick={() => setTab('security')}
            className={`inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl text-xs font-semibold transition-colors ${
              tab === 'security'
                ? 'bg-blue-600 text-white'
                : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300'
            }`}
          >
            <Shield className="w-3.5 h-3.5" />
            <span>Security</span>
          </button>
        </div>
      </div>

      {tab === 'profile' ? (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
          {/* Edit Basic Details */}
          <form
            onSubmit={handleSaveProfile}
            className="lg:col-span-7 p-6 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm space-y-4"
          >
            <h2 className="text-base font-bold text-slate-900 dark:text-white">Personal Information</h2>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div>
                <label className="block text-xs font-semibold text-slate-600 dark:text-slate-300 mb-1.5">
                  First Name
                </label>
                <input
                  type="text"
                  required
                  value={firstName}
                  onChange={(e) => setFirstName(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-xl text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold text-slate-600 dark:text-slate-300 mb-1.5">
                  Last Name
                </label>
                <input
                  type="text"
                  required
                  value={lastName}
                  onChange={(e) => setLastName(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-xl text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
                />
              </div>
            </div>

            <div>
              <label className="block text-xs font-semibold text-slate-600 dark:text-slate-300 mb-1.5">
                <Mail className="w-3.5 h-3.5 inline mr-1" /> Email Address
              </label>
              <input
                type="email"
                disabled
                value={user?.email || ''}
                className="w-full px-3.5 py-2.5 rounded-xl text-sm bg-slate-100 dark:bg-slate-900/50 border border-slate-200 dark:border-slate-800 text-slate-500 cursor-not-allowed"
              />
            </div>

            <div>
              <label className="block text-xs font-semibold text-slate-600 dark:text-slate-300 mb-1.5">
                <Phone className="w-3.5 h-3.5 inline mr-1" /> Phone Number
              </label>
              <input
                type="tel"
                value={phone}
                onChange={(e) => setPhone(e.target.value)}
                placeholder="Optional phone number"
                className="w-full px-3.5 py-2.5 rounded-xl text-sm bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white"
              />
            </div>

            <div className="pt-2">
              <button
                type="submit"
                disabled={saving}
                className="inline-flex items-center gap-2 px-5 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold shadow-sm disabled:opacity-60"
              >
                {saving ? <Loader2 className="w-4 h-4 animate-spin" /> : <Save className="w-4 h-4" />}
                <span>Save Changes</span>
              </button>
            </div>
          </form>

          {/* Exam Officer CRF Signature Quick Card */}
          <div className="lg:col-span-5 p-6 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm flex flex-col justify-between space-y-4">
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <h2 className="text-base font-bold text-slate-900 dark:text-white flex items-center gap-2">
                  <FileSignature className="w-4 h-4 text-blue-600" />
                  Official CRF Signature
                </h2>
                {examOfficerSig && (
                  <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-emerald-600 dark:text-emerald-400">
                    <CheckCircle2 className="w-3.5 h-3.5" /> Active
                  </span>
                )}
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                Your uploaded Exam Officer signature is stamped onto student Course Registration Forms.
              </p>

              <div className="h-32 rounded-xl border border-slate-200 dark:border-slate-800 flex items-center justify-center p-3 bg-[radial-gradient(#cbd5e1_1px,transparent_1px)] dark:bg-[radial-gradient(#1e293b_1px,transparent_1px)] [background-size:12px_12px] bg-slate-50 dark:bg-slate-950/60">
                {examOfficerSig ? (
                  <img
                    src={getCRFSignatureImageUrl(examOfficerSig.file_path) ?? undefined}
                    alt="Exam Officer Signature"
                    className="max-h-full max-w-full object-contain"
                  />
                ) : (
                  <span className="text-xs text-slate-400">No signature uploaded yet</span>
                )}
              </div>
            </div>

            <Link
              to={tenantPath(urlCode, '/eo/crf-signing')}
              className="inline-flex items-center justify-center gap-2 px-4 py-2.5 rounded-xl bg-slate-900 dark:bg-blue-600 hover:opacity-90 text-white text-xs font-semibold transition-opacity"
            >
              <FileSignature className="w-4 h-4" />
              <span>{examOfficerSig ? 'Manage Signature' : 'Upload Signature'}</span>
            </Link>
          </div>
        </div>
      ) : (
        <div className="space-y-6">
          <ChangePasswordCard />
          <DeleteAccountCard />
        </div>
      )}
    </div>
  );
}
