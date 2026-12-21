import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Check,
  CheckCircle2,
  Download,
  ExternalLink,
  FileSignature,
  Loader2,
  Search,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import { useNotification } from '../../hooks/useNotification';
import { getErrorMessage } from '../../utils/errors';
import {
  deleteCRFSignatureAsset,
  getCRFSignatureImageUrl,
  listAllCRFHistory,
  listCRFSignatureAssets,
  uploadCRFSignatureAsset,
  type CRFSignatureAsset,
} from '../../api/crf-signing';

function formatUpdatedDate(dateStr?: string) {
  if (!dateStr) return '';
  try {
    return new Date(dateStr).toLocaleDateString('en-GB', {
      day: '2-digit',
      month: 'short',
      year: 'numeric',
    });
  } catch {
    return dateStr;
  }
}

export default function ExamOfficerCRFSignaturePage() {
  const { success, error: notifyError } = useNotification();
  const [assets, setAssets] = useState<CRFSignatureAsset[]>([]);
  const [submissions, setSubmissions] = useState<any[]>([]);

  // History filters
  const [search, setSearch] = useState('');
  const [levelFilter, setLevelFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState('all');

  // Upload & ink extraction modal state
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [rawImageSrc, setRawImageSrc] = useState<string | null>(null);
  const [processedImageBlob, setProcessedImageBlob] = useState<Blob | null>(null);
  const [processedDataUrl, setProcessedDataUrl] = useState<string | null>(null);
  const [inkStrength, setInkStrength] = useState<number>(50);
  const [keepOriginalColor, setKeepOriginalColor] = useState<boolean>(true);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const { isLoading: loading } = useQuery({
    queryKey: ['exam-officer-crf-signing'],
    queryFn: async () => {
      const [assetsRes, historyRes] = await Promise.allSettled([listCRFSignatureAssets(), listAllCRFHistory()]);
      if (assetsRes.status === 'fulfilled' && Array.isArray(assetsRes.value)) {
        setAssets(assetsRes.value);
      }
      if (historyRes.status === 'fulfilled' && Array.isArray(historyRes.value)) {
        setSubmissions(historyRes.value);
      }
      return true;
    },
    staleTime: 60_000,
  });

  const examOfficerAsset = useMemo(() => assets.find((a) => a.kind === 'exam_officer') ?? null, [assets]);
  const hodAsset = useMemo(() => assets.find((a) => a.kind === 'hod') ?? null, [assets]);

  const filteredSubmissions = useMemo(() => {
    const q = search.trim().toLowerCase();
    return submissions.filter((sub) => {
      if (levelFilter !== 'all' && String(sub.level) !== levelFilter) return false;
      if (statusFilter !== 'all' && sub.status !== statusFilter) return false;
      if (q) {
        const name = (sub.student_name || '').toLowerCase();
        const matric = (sub.matric_number || '').toLowerCase();
        if (!name.includes(q) && !matric.includes(q)) return false;
      }
      return true;
    });
  }, [submissions, search, levelFilter, statusFilter]);

  const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!file.type.includes('image/png') && !file.type.includes('image/jpeg')) {
      notifyError('Invalid File', 'Please select a PNG or JPEG image of your signature.');
      return;
    }
    setSelectedFile(file);
    const reader = new FileReader();
    reader.onload = (ev) => {
      setRawImageSrc(ev.target?.result as string);
      setModalOpen(true);
    };
    reader.readAsDataURL(file);
  };

  useEffect(() => {
    if (!rawImageSrc) return;
    const img = new Image();
    img.crossOrigin = 'anonymous';
    img.src = rawImageSrc;
    img.onload = () => {
      const canvas = document.createElement('canvas');
      canvas.width = img.width;
      canvas.height = img.height;
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.drawImage(img, 0, 0);
      const imgData = ctx.getImageData(0, 0, canvas.width, canvas.height);
      const d = imgData.data;
      const threshold = 180 + (inkStrength / 100) * 60;

      for (let i = 0; i < d.length; i += 4) {
        const lum = 0.299 * d[i] + 0.587 * d[i + 1] + 0.114 * d[i + 2];
        if (lum >= threshold) {
          d[i + 3] = 0;
        } else {
          d[i + 3] = Math.round(Math.min(1, Math.max(0, (threshold - lum) / 30)) * 255);
          if (!keepOriginalColor) {
            d[i] = 15;
            d[i + 1] = 23;
            d[i + 2] = 42;
          }
        }
      }
      ctx.putImageData(imgData, 0, 0);
      setProcessedDataUrl(canvas.toDataURL('image/png'));
      canvas.toBlob((blob) => {
        if (blob) setProcessedImageBlob(blob);
      }, 'image/png');
    };
  }, [rawImageSrc, inkStrength, keepOriginalColor]);

  const handleSaveSignature = async () => {
    if (!selectedFile) return;
    try {
      setSaving(true);
      const fileToUpload = processedImageBlob
        ? new File([processedImageBlob], selectedFile.name.replace(/\.[^/.]+$/, '.png'), {
            type: 'image/png',
          })
        : selectedFile;
      const updated = await uploadCRFSignatureAsset('exam_officer', fileToUpload);
      setAssets((prev) => [...prev.filter((a) => a.kind !== 'exam_officer'), updated]);
      success('Signature Saved', 'Your Exam Officer signature has been updated for student course forms.');
      setModalOpen(false);
      setRawImageSrc(null);
      setSelectedFile(null);
    } catch (err) {
      notifyError('Upload Failed', getErrorMessage(err, 'Could not upload Exam Officer signature'));
    } finally {
      setSaving(false);
    }
  };

  const handleRemoveSignature = async () => {
    try {
      setDeleting(true);
      await deleteCRFSignatureAsset('exam_officer');
      setAssets((prev) => prev.filter((a) => a.kind !== 'exam_officer'));
      success('Signature Removed', 'Exam Officer signature has been removed.');
    } catch (err) {
      notifyError('Delete Failed', getErrorMessage(err, 'Could not remove signature'));
    } finally {
      setDeleting(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-slate-900 dark:text-white tracking-tight flex items-center gap-2">
            <FileSignature className="w-6 h-6 text-blue-600" />
            Course Form Signature
          </h1>
          <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">
            Upload and manage the official Exam Officer signature stamped onto student Course Registration Forms.
          </p>
        </div>

        <div className="inline-flex items-center gap-2 px-3 py-1.5 rounded-full text-xs font-semibold bg-slate-100 dark:bg-slate-800 border border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300 self-start">
          <span>HOD Signature:</span>
          {hodAsset ? (
            <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400">
              <CheckCircle2 className="w-3.5 h-3.5" /> Ready
            </span>
          ) : (
            <span className="text-amber-600 dark:text-amber-400">Not set by HOD</span>
          )}
        </div>
      </div>

      {/* Exam Officer Signature Card */}
      <div className="p-6 rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm">
        <div className="flex flex-col md:flex-row md:items-center gap-6">
          <div className="flex-1 space-y-3">
            <div className="flex items-center gap-3">
              <h2 className="text-base font-bold text-slate-900 dark:text-white">Exam Officer Signature</h2>
              {examOfficerAsset ? (
                <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-semibold bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 border border-emerald-500/30">
                  <Check className="w-3 h-3 stroke-[3]" /> Configured
                </span>
              ) : (
                <span className="inline-flex items-center px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-amber-500/15 text-amber-600 dark:text-amber-400">
                  Not set
                </span>
              )}
            </div>
            <p className="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
              Sign on plain white paper, take a clear photo, and upload it here. The background is automatically
              stripped so only crisp signature ink appears on students&apos; PDFs.{' '}
              {examOfficerAsset?.uploaded_at && (
                <span>Last updated {formatUpdatedDate(examOfficerAsset.uploaded_at)}.</span>
              )}
            </p>

            <div className="flex items-center gap-2 pt-2">
              <input
                ref={fileInputRef}
                type="file"
                accept="image/png,image/jpeg"
                className="hidden"
                onChange={handleFileChange}
              />
              <button
                type="button"
                onClick={() => {
                  if (fileInputRef.current) {
                    fileInputRef.current.value = '';
                    fileInputRef.current.click();
                  }
                }}
                className="inline-flex items-center gap-2 px-4 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold shadow-sm transition-colors"
              >
                <Upload className="w-4 h-4" />
                <span>{examOfficerAsset ? 'Replace Signature' : 'Upload Signature'}</span>
              </button>

              {examOfficerAsset && (
                <button
                  type="button"
                  disabled={deleting}
                  onClick={handleRemoveSignature}
                  className="inline-flex items-center gap-1.5 px-4 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-rose-500/10 hover:border-rose-500/40 text-xs font-semibold text-slate-700 dark:text-slate-300 hover:text-rose-500 transition-colors"
                >
                  {deleting ? <Loader2 className="w-4 h-4 animate-spin" /> : <Trash2 className="w-4 h-4" />}
                  <span>Remove</span>
                </button>
              )}
            </div>
          </div>

          <div className="w-full md:w-72 h-36 rounded-xl border border-slate-200 dark:border-slate-800 flex items-center justify-center p-4 bg-[radial-gradient(#cbd5e1_1px,transparent_1px)] dark:bg-[radial-gradient(#1e293b_1px,transparent_1px)] [background-size:12px_12px] bg-slate-50 dark:bg-slate-950/60">
            {loading ? (
              <Loader2 className="w-5 h-5 animate-spin text-slate-400" />
            ) : examOfficerAsset ? (
              <img
                src={getCRFSignatureImageUrl(examOfficerAsset.file_path) ?? undefined}
                alt="Exam Officer Signature"
                className="max-h-full max-w-full object-contain"
              />
            ) : (
              <p className="text-xs text-slate-400 font-medium text-center">No Exam Officer signature uploaded yet</p>
            )}
          </div>
        </div>
      </div>

      {/* Submitted Course Forms */}
      <div className="rounded-2xl bg-white dark:bg-[#0f172a]/60 border border-slate-200 dark:border-slate-800 shadow-sm overflow-hidden">
        <div className="p-5 border-b border-slate-200 dark:border-slate-800 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div>
            <h2 className="text-base font-bold text-slate-900 dark:text-white">Student Course Forms</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              Review signed and draft course registration forms across the department.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                placeholder="Search student or matric..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="pl-9 pr-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-900 dark:text-white focus:outline-none focus:ring-1 focus:ring-blue-500"
              />
            </div>
            <select
              value={levelFilter}
              onChange={(e) => setLevelFilter(e.target.value)}
              className="px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
            >
              <option value="all">All levels</option>
              <option value="100">100L</option>
              <option value="200">200L</option>
              <option value="300">300L</option>
              <option value="400">400L</option>
              <option value="500">500L</option>
            </select>
            <select
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              className="px-3 py-2 rounded-xl text-xs bg-slate-50 dark:bg-slate-900 border border-slate-200 dark:border-slate-700 text-slate-700 dark:text-slate-300"
            >
              <option value="all">All statuses</option>
              <option value="completed">Signed</option>
              <option value="draft">Draft</option>
            </select>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs sm:text-sm">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400">
                <th className="py-3 px-5">Student</th>
                <th className="py-3 px-4">Level</th>
                <th className="py-3 px-4">Session</th>
                <th className="py-3 px-4">Status</th>
                <th className="py-3 px-5 text-right">Files</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/60">
              {filteredSubmissions.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-10 text-center text-slate-500 dark:text-slate-400 text-xs">
                    No course forms match your current filters.
                  </td>
                </tr>
              ) : (
                filteredSubmissions.map((sub) => (
                  <tr key={sub.id} className="hover:bg-slate-50/50 dark:hover:bg-slate-800/20">
                    <td className="py-3 px-5">
                      <p className="font-semibold text-slate-900 dark:text-white">{sub.student_name || 'Student'}</p>
                      <p className="text-[11px] text-slate-500">{sub.matric_number || '—'}</p>
                    </td>
                    <td className="py-3 px-4">{sub.level ? `${sub.level}L` : '—'}</td>
                    <td className="py-3 px-4">
                      <p className="text-slate-800 dark:text-slate-200">{sub.session_name || 'Current'}</p>
                      <p className="text-[11px] text-slate-400 capitalize">{sub.semester_name || ''}</p>
                    </td>
                    <td className="py-3 px-4">
                      {sub.status === 'completed' ? (
                        <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-semibold bg-emerald-500/15 text-emerald-600 dark:text-emerald-400">
                          <Check className="w-3 h-3" /> Signed
                        </span>
                      ) : (
                        <span className="inline-flex items-center px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-amber-500/15 text-amber-600 dark:text-amber-400">
                          Draft
                        </span>
                      )}
                    </td>
                    <td className="py-3 px-5 text-right">
                      <div className="inline-flex items-center gap-2">
                        {sub.status === 'completed' && sub.signed_file_path && (
                          <a
                            href={sub.signed_file_path}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold"
                          >
                            <Download className="w-3.5 h-3.5" /> Signed
                          </a>
                        )}
                        {sub.original_file_path && (
                          <a
                            href={sub.original_file_path}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-700 text-xs text-slate-700 dark:text-slate-300"
                          >
                            <ExternalLink className="w-3.5 h-3.5" /> Original
                          </a>
                        )}
                      </div>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Signature Extraction Modal */}
      {modalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-xs p-4">
          <div className="w-full max-w-lg rounded-2xl bg-white dark:bg-[#0f172a] border border-slate-200 dark:border-slate-800 p-6 space-y-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-base font-bold text-slate-900 dark:text-white">Preview &amp; Clean Signature</h3>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="h-44 rounded-xl border border-slate-200 dark:border-slate-800 flex items-center justify-center p-4 bg-[radial-gradient(#cbd5e1_1px,transparent_1px)] dark:bg-[radial-gradient(#1e293b_1px,transparent_1px)] [background-size:12px_12px] bg-slate-50 dark:bg-slate-950">
              {processedDataUrl ? (
                <img
                  src={processedDataUrl}
                  alt="Processed signature"
                  className="max-h-full max-w-full object-contain"
                />
              ) : (
                <Loader2 className="w-5 h-5 animate-spin text-slate-400" />
              )}
            </div>

            <div className="space-y-3">
              <div>
                <div className="flex items-center justify-between text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
                  <span>Ink sensitivity</span>
                  <span>{inkStrength}%</span>
                </div>
                <input
                  type="range"
                  min={0}
                  max={100}
                  value={inkStrength}
                  onChange={(e) => setInkStrength(Number(e.target.value))}
                  className="w-full"
                />
              </div>

              <label className="flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={keepOriginalColor}
                  onChange={(e) => setKeepOriginalColor(e.target.checked)}
                />
                <span>Keep original ink color</span>
              </label>
            </div>

            <div className="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="px-4 py-2 rounded-xl text-xs font-semibold text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={saving}
                onClick={handleSaveSignature}
                className="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-500 text-white text-xs font-semibold disabled:opacity-60"
              >
                {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>Save Signature</span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
