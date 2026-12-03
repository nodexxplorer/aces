import { useState } from 'react';
import { NavLink, useNavigate, useLocation } from 'react-router-dom';
import { useAuthStore } from '../../stores/authStore';
import { departmentAdminPath } from '../../config/departmentAdminPaths';
import { useProfilePath } from '../../hooks/useDashboardPath';
import { useRBAC } from '../../hooks/useRBAC';
import { useAuth } from '../../hooks/useAuth';
import { DepartmentLogo } from '../../components/branding/DepartmentBrand';
import { useCurrentDepartment } from '../../components/branding/department';
import { getMediaUrl } from '../../api/client';
import { formatDepartmentDisplayName } from '../../config/department';
import { cn } from '../../utils/cn';
import {
  LayoutDashboard,
  BookOpen,
  CreditCard,
  FileSignature,
  HelpCircle,
  Calendar,
  User,
  BookMarked,
  Users,
  UserCheck,
  ShieldAlert,
  Settings,
  TrendingUp,
  ChevronLeft,
  ChevronDown,
  LogOut,
  X,
  BarChart3,
  Clock,
  Megaphone,
  Wrench,
  Bell,
  FileClock,
  GraduationCap,
  MessagesSquare,
  Wallet,
  ChartColumn,
  UsersRound,
  Coins,
  AlertTriangle,
  FileText,
  Check,
  PenLine,
} from 'lucide-react';
import type { UserRole } from '../../types';

interface SidebarProps {
  collapsed: boolean;
  onToggleCollapse: () => void;
  mobileOpen: boolean;
  onMobileClose: () => void;
}

interface MenuItem {
  label: string;
  path: string;
  icon: React.ComponentType<{ className?: string }>;
  roles?: UserRole[];
}

interface NavSection {
  title: string;
  icon: React.ComponentType<{ className?: string }>;
  key: string;
  items: (MenuItem & { icon: React.ComponentType<{ className?: string }> })[];
  locked?: boolean;
  lockMessage?: string;
  roles?: UserRole[];
}

const menuItems: MenuItem[] = [
  {
    label: 'Dashboard',
    path: '/dashboard',
    icon: LayoutDashboard,
    roles: [
      'student',
      'lecturer',
      'class_rep',
      'class_bursar',
      'dept_bursar',
      'alumni',
      'project_coordinator',
      'event_coordinator',
      'alumni_rep',
    ],
  },

  {
    label: 'Communication',
    path: '/i/communication',
    icon: Bell,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },

  // {
  //   label: 'My Results',
  //   path: '/i/results',
  //   icon: Award,
  //   roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  // },
  {
    label: 'GPA Tools',
    path: '/i/gpa',
    icon: TrendingUp,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },
  {
    label: 'Courses Registration',
    path: '/i/courses',
    icon: BookMarked,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },
  {
    label: 'Complaints',
    path: '/i/complaints',
    icon: HelpCircle,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },

  {
    label: 'Payments & Dues',
    path: '/i/payments',
    icon: CreditCard,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },
  {
    label: 'Course Form Signing',
    path: '/i/course-form-signing',
    icon: FileSignature,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },
  {
    label: 'Attendance',
    path: '/i/attendance',
    icon: Check,
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
  },

  { label: 'Connect', path: '/connect', icon: Users },
  { label: 'Lecturer Portal', path: '/l/dashboard', icon: LayoutDashboard, roles: ['lecturer'] },
  { label: 'Attendance', path: '/l/attendance', icon: Check, roles: ['lecturer'] },
  { label: 'Class List', path: '/l/class-list', icon: Users, roles: ['lecturer'] },

  { label: 'Admin Portal', path: '/admin', icon: LayoutDashboard, roles: ['hod', 'delegated_admin', 'admin'] },
  // {
  //   label: 'Results Management',
  //   path: '/admin/results/manage',
  //   icon: ClipboardList,
  //   roles: ['hod', 'delegated_admin', 'admin'],
  // },
  { label: 'User Directory', path: '/admin/users', icon: Users, roles: ['hod', 'delegated_admin', 'admin'] },
  {
    label: 'Lecturer Management',
    path: '/admin/lecturers',
    icon: FileClock,
    roles: ['hod', 'delegated_admin', 'admin'],
  },
  {
    label: 'User Roles and Permissions',
    path: '/admin/user-roles',
    icon: ShieldAlert,
    roles: ['hod', 'delegated_admin', 'admin'],
  },
  { label: 'Analytics', path: '/admin/analytics', icon: BarChart3, roles: ['hod', 'delegated_admin', 'admin'] },
  {
    label: 'Revenue Forecast',
    path: '/admin/revenue-forecast',
    icon: TrendingUp,
    roles: ['hod', 'delegated_admin', 'admin'],
  },
  { label: 'Course Hub', path: '/admin/course-hub', icon: BookOpen, roles: ['hod', 'delegated_admin', 'admin'] },
  { label: 'Sessions', path: '/admin/sessions', icon: Calendar, roles: ['hod', 'delegated_admin', 'admin'] },
  { label: 'Attendance', path: '/admin/attendance', icon: Check, roles: ['hod', 'delegated_admin', 'admin'] },
  { label: 'Announcements', path: '/admin/announcements', icon: Megaphone, roles: ['hod', 'delegated_admin', 'admin'] },
  // { label: 'Academics', path: '/admin/academics', icon: GraduationCap, roles: ['hod', 'delegated_admin', 'admin'] },
  // { label: 'Complaints', path: '/admin/complaints', icon: HelpCircle, roles: ['hod', 'delegated_admin', 'admin'] },
  // { label: 'Alumni Mgmt', path: '/admin/alumni', icon: GraduationCap, roles: ['hod', 'delegated_admin', 'admin'] },
  // {
  //   label: 'Job Moderation',
  //   path: '/admin/job-moderation',
  //   icon: Briefcase,
  //   roles: ['hod', 'delegated_admin', 'admin'],
  // },
  { label: 'At-Risk Students', path: '/admin/at-risk', icon: ShieldAlert, roles: ['hod', 'delegated_admin', 'admin'] },
  {
    label: 'CRF Signatures',
    path: '/admin/crf-signing',
    icon: FileSignature,
    roles: ['hod', 'delegated_admin', 'admin'],
  },
  // { label: 'Expenses', path: '/admin/expenses', icon: DollarSign, roles: ['hod', 'delegated_admin', 'admin'] },
  { label: 'Operations and Issues', path: '/admin/system', icon: Wrench, roles: ['hod', 'delegated_admin', 'admin'] },

  // { label: 'AI Blueprint', path: '/ai-blueprint', icon: Brain, roles: ['hod', 'delegated_admin', 'admin'] },

  { label: 'Profile', path: '/admin/profile', icon: User, roles: ['hod', 'delegated_admin', 'admin'] },
  { label: 'Profile', path: '/l/profile', icon: User, roles: ['lecturer'] },
];

const studentSections: NavSection[] = [
  {
    title: 'MENU',
    icon: LayoutDashboard,
    key: 'student_menu',
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
    items: [
      { label: 'Dashboard', path: '/i/dashboard', icon: LayoutDashboard },
      { label: 'Communication', path: '/i/communication', icon: Bell },
      { label: 'Connect', path: '/connect', icon: Users },
    ],
  },
  {
    title: 'ACADEMICS',
    icon: GraduationCap,
    key: 'student_academics',
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
    items: [
      { label: 'GPA Tools', path: '/i/gpa', icon: TrendingUp },
      { label: 'Course Registration', path: '/i/courses', icon: BookMarked },
      { label: 'Course Form Signing', path: '/i/course-form-signing', icon: FileSignature },
      { label: 'Attendance', path: '/i/attendance', icon: Check },
    ],
  },
  {
    title: 'FINANCE',
    icon: Wallet,
    key: 'student_finance',
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
    items: [{ label: 'Payments & Dues', path: '/i/payments', icon: CreditCard }],
  },
  {
    title: 'GENERAL',
    icon: Settings,
    key: 'student_general',
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
    items: [
      { label: 'Complaints', path: '/i/complaints', icon: HelpCircle },
      { label: 'Profile', path: '/i/profile', icon: User },
    ],
  },
];

const mobileSections: NavSection[] = [
  {
    title: 'ACADEMICS',
    icon: GraduationCap,
    key: 'academics',
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
    items: [
      // { label: 'My Results', path: '/i/results', icon: Award },
      { label: 'GPA Tools', path: '/i/gpa', icon: TrendingUp },
      // { label: 'Study Planner', path: '/i/study-planner', icon: ClipboardList },
      { label: 'Courses Registration', path: '/i/courses', icon: BookMarked },
      { label: 'Course Form Signing', path: '/i/course-form-signing', icon: FileSignature },
      { label: 'My Attendance', path: '/i/attendance', icon: Check },
      { label: 'Complaints', path: '/i/complaints', icon: HelpCircle },
    ],
  },
  {
    title: 'COMMUNITY',
    icon: MessagesSquare,
    key: 'community',
    items: [
      { label: 'Connect', path: '/connect', icon: Users },
      { label: 'Communication', path: '/i/communication', icon: Bell },
      // { label: 'Find a Mentor', path: '/i/find-mentor', icon: GraduationCap },

      // { label: 'Notice Board', path: '/i/notice-board', icon: Pin },
    ],
  },
  {
    title: 'FINANCE',
    icon: Wallet,
    key: 'finance',
    roles: ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'],
    items: [{ label: 'Payments & Dues', path: '/i/payments', icon: CreditCard }],
  },
  {
    title: 'OVERVIEW',
    icon: ChartColumn,
    key: 'admin_overview',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [{ label: 'Dashboard', path: '/admin/dashboard', icon: LayoutDashboard }],
  },
  {
    title: 'ACADEMICS',
    icon: GraduationCap,
    key: 'admin_academics',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [
      { label: 'Semesters & Registration', path: '/admin/sessions', icon: Calendar },
      { label: 'Courses', path: '/admin/course-hub', icon: BookOpen },
      { label: 'Attendance', path: '/admin/attendance', icon: Check },
      { label: 'Course Forms', path: '/admin/crf-signing', icon: FileSignature },
    ],
  },
  {
    title: 'PEOPLE & ACCESS',
    icon: UsersRound,
    key: 'admin_users',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [
      { label: 'Users', path: '/admin/users', icon: Users },
      { label: 'Invitations', path: '/admin/invitations', icon: UsersRound },
    ],
  },
  {
    title: 'FINANCE',
    icon: Wallet,
    key: 'admin_finance',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [{ label: 'Dues & Payments', path: '/admin/duesmanagement', icon: CreditCard }],
  },
  {
    title: 'COMMUNICATE',
    icon: Megaphone,
    key: 'admin_comms',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [
      { label: 'Announcements', path: '/admin/announcements', icon: Megaphone },
      { label: 'Support', path: '/admin/system', icon: HelpCircle },
    ],
  },
  {
    title: 'INSIGHTS',
    icon: BarChart3,
    key: 'admin_insights',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [
      { label: 'Reports & Analytics', path: '/admin/analytics', icon: BarChart3 },
      { label: 'Class Rep Reports', path: '/admin/reports', icon: FileText },
    ],
  },
  {
    title: 'SYSTEM',
    icon: FileClock,
    key: 'admin_system',
    roles: ['hod', 'delegated_admin', 'admin'],
    items: [{ label: 'Profile', path: '/admin/profile?tab=overview', icon: FileClock }],
  },
];

/* Class rep and bursar each have their own sidebar, matching the PDF portal designs. */
const classRepSections: NavSection[] = [
  {
    title: 'OVERVIEW',
    icon: LayoutDashboard,
    key: 'rep_overview',
    roles: ['class_rep'],
    items: [
      { label: 'Dashboard', path: '/rep/dashboard', icon: LayoutDashboard },
      { label: 'Connect', path: '/connect', icon: Users },
    ],
  },
  {
    title: 'CLASS MANAGEMENT',
    icon: Users,
    key: 'rep_management',
    roles: ['class_rep'],
    items: [
      { label: 'Pending Registrations', path: '/rep/pending', icon: ShieldAlert },
      { label: 'Attendance', path: '/rep/attendance', icon: Check },
      { label: 'Class List', path: '/rep/class-list', icon: Users },
      { label: 'Notify Classmates', path: '/rep/notify', icon: Megaphone },
      { label: 'Reports', path: '/rep/reports', icon: FileText },
    ],
  },
  {
    title: 'ACCOUNT',
    icon: User,
    key: 'rep_account',
    roles: ['class_rep'],
    items: [{ label: 'Profile', path: '/i/profile', icon: User }],
  },
];

const lecturerSections: NavSection[] = [
  {
    title: 'OVERVIEW',
    icon: LayoutDashboard,
    key: 'lecturer_overview',
    roles: ['lecturer'],
    items: [{ label: 'Dashboard', path: '/l/dashboard', icon: LayoutDashboard }],
  },
  {
    title: 'TEACHING',
    icon: BookOpen,
    key: 'lecturer_teaching',
    roles: ['lecturer'],
    items: [
      { label: 'My courses', path: '/l/dashboard', icon: BookOpen },
      { label: 'Class lists', path: '/l/class-list', icon: Users },
      { label: 'Attendance', path: '/l/attendance', icon: Check },
      { label: 'Leave requests', path: '/l/leave', icon: Calendar },
    ],
  },
  {
    title: 'COMMUNITY',
    icon: MessagesSquare,
    key: 'lecturer_community',
    roles: ['lecturer'],
    items: [
      { label: 'Connect', path: '/connect', icon: Users },
      { label: 'Announcements', path: '/l/announcements', icon: Megaphone },
    ],
  },
];

const bursarSections: NavSection[] = [
  {
    title: 'OVERVIEW',
    icon: LayoutDashboard,
    key: 'bursar_overview',
    roles: ['class_bursar', 'dept_bursar'],
    items: [
      { label: 'Dashboard', path: '/bu/dashboard', icon: LayoutDashboard },
      { label: 'Connect', path: '/connect', icon: Users },
    ],
  },
  {
    title: 'FINANCE',
    icon: Coins,
    key: 'bursar_finance',
    roles: ['class_bursar', 'dept_bursar'],
    items: [
      { label: 'Dues Management', path: '/bu/dues', icon: CreditCard },
      { label: 'Verify Payments', path: '/bu/verify', icon: Check },
      { label: 'Record Payment', path: '/bu/record', icon: PenLine },
    ],
  },
  {
    title: 'MONITORING',
    icon: BarChart3,
    key: 'bursar_monitoring',
    roles: ['class_bursar', 'dept_bursar'],
    items: [
      { label: 'Defaulters List', path: '/bu/defaulters', icon: AlertTriangle },
      { label: 'Payment History', path: '/bu/history', icon: Clock },
    ],
  },
  {
    title: 'ACCOUNT',
    icon: User,
    key: 'bursar_account',
    roles: ['class_bursar', 'dept_bursar'],
    items: [{ label: 'Profile', path: '/i/profile', icon: User }],
  },
];

const examOfficerSections: NavSection[] = [
  {
    title: 'OVERVIEW',
    icon: LayoutDashboard,
    key: 'eo_overview',
    roles: ['exam_officer'],
    items: [
      { label: 'Dashboard', path: '/eo/dashboard', icon: LayoutDashboard },
      { label: 'Connect', path: '/connect', icon: Users },
    ],
  },
  {
    title: 'COURSE FORMS & COURSES',
    icon: FileSignature,
    key: 'eo_crf',
    roles: ['exam_officer'],
    items: [
      { label: 'Course Forms', path: '/eo/crf-signing', icon: FileSignature },
      { label: 'Courses', path: '/eo/courses', icon: BookOpen },
      { label: 'Assign Courses', path: '/eo/assign-courses', icon: UserCheck },
      { label: 'Attendance', path: '/eo/attendance', icon: Check },
    ],
  },
  {
    title: 'ACCOUNT',
    icon: User,
    key: 'eo_account',
    roles: ['exam_officer'],
    items: [{ label: 'Profile', path: '/eo/profile', icon: User }],
  },
];

const Sidebar = ({ collapsed, onToggleCollapse, mobileOpen, onMobileClose }: SidebarProps) => {
  const [isHovered, setIsHovered] = useState(false);
  const isExpanded = !collapsed || isHovered;
  const location = useLocation();
  // Admin links carry the department's short name: /co/admin, /ee/admin, ...
  const urlCode = useAuthStore((s) => s.user?.tenant?.urlCode);
  const { activeRole } = useRBAC();
  const { user, logout } = useAuth();
  const department = useCurrentDepartment();
  // Every group starts open, so no item is hidden behind a closed group (the
  // drawer used to open with Community and Finance shut). A group can still be
  // closed by hand. We include keys from all role section arrays so every role
  // starts fully expanded.
  const [expandedSections, setExpandedSections] = useState<string[]>(() => [
    ...mobileSections.map((s) => s.key),
    ...studentSections.map((s) => s.key),
    ...classRepSections.map((s) => s.key),
    ...bursarSections.map((s) => s.key),
    ...lecturerSections.map((s) => s.key),
    ...examOfficerSections.map((s) => s.key),
  ]);

  const isPendingApproval =
    user &&
    user.onboardingCompleted !== false &&
    user.isApproved === false &&
    user.isActive !== false &&
    ['student', 'lecturer'].includes(activeRole || '');

  const toggleSection = (key: string) => {
    setExpandedSections((prev) => (prev.includes(key) ? prev.filter((s) => s !== key) : [...prev, key]));
  };

  const filteredItems = menuItems.filter((item) => {
    if (!item.roles) return true;
    return item.roles.includes(activeRole);
  });

  const isAlumni = user?.roles.includes('alumni');

  // Desktop grouping — every role now has its own section layout. The flat
  // menuItems list is kept only as a fallback for any unrecognised role.
  const isStudentLike = ['student', 'project_coordinator', 'event_coordinator', 'alumni_rep'].includes(activeRole);
  const isAdminLike = ['hod', 'delegated_admin', 'admin'].includes(activeRole);
  const isBursar = ['class_bursar', 'dept_bursar'].includes(activeRole);
  const roleSections: NavSection[] | null =
    activeRole === 'class_rep'
      ? classRepSections
      : isBursar
        ? bursarSections
        : activeRole === 'lecturer'
          ? lecturerSections
          : activeRole === 'exam_officer'
            ? examOfficerSections
            : null;
  const desktopSections = isStudentLike
    ? studentSections
    : isAdminLike
      ? mobileSections.filter((s) => s.key.startsWith('admin_'))
      : roleSections;
  const roleProfilePath = useProfilePath();
  const navigate = useNavigate();

  const _dashboardItem: MenuItem = {
    label: 'Dashboard',
    path: isAdminLike ? '/admin/dashboard' : isStudentLike ? '/i/dashboard' : '/l/dashboard',
    icon: LayoutDashboard,
  };
  const _profileItem: MenuItem = {
    label: 'Profile',
    path: roleProfilePath,
    icon: User,
  };

  const renderDesktopItem = (item: MenuItem) => {
    const Icon = item.icon;
    const isCommunication = item.path === '/i/communication';
    const isDuesFinanceActive =
      item.label === 'Dues & Payments' &&
      (location.pathname.includes('/admin/duesmanagement') ||
        location.pathname.includes('/admin/transactions') ||
        location.pathname.includes('/admin/revenue-forecast'));
    return (
      <NavLink
        key={item.path}
        to={departmentAdminPath(urlCode, item.path)}
        className={({ isActive }) =>
          cn(
            'flex items-center justify-between mx-1.5 p-2 rounded-xl transition-all duration-150',
            isExpanded && 'md:px-3 md:py-2 md:mx-2 md:text-xs md:font-medium',
            isActive || isDuesFinanceActive
              ? 'bg-white text-[var(--primary)] shadow-sm dark:bg-[#1c1e22] dark:text-[#4f9bff] font-semibold border border-[var(--border)]/40'
              : 'text-[var(--text-muted)] hover:bg-[var(--surface)] hover:text-[var(--text)]',
          )
        }
        title={item.label}
      >
        <div className="flex items-center gap-3 min-w-0">
          <Icon className="w-4 h-4 shrink-0" />
          {isExpanded && <span className="hidden md:inline truncate">{item.label}</span>}
        </div>
        {isExpanded && isCommunication && (
          <span className="hidden md:flex h-4 w-4 items-center justify-center rounded-full bg-[#1a66d6] text-[9px] font-bold text-white">
            1
          </span>
        )}
      </NavLink>
    );
  };

  const renderDesktopSection = (section: NavSection) => {
    const showLocked = section.locked && !isAlumni;
    return (
      <div key={section.key} className="mt-4 first:mt-0">
        {isExpanded ? (
          <p className="hidden md:block px-5 mb-1.5 text-[10px] font-bold uppercase tracking-widest text-[var(--text-muted)]">
            {section.title}
          </p>
        ) : (
          <div className="mx-4 my-2 border-t border-[var(--border)]/40" />
        )}
        {showLocked
          ? isExpanded && (
              <p className="hidden md:block px-5 py-1 text-xs text-surface-400 dark:text-surface-500 italic">
                {section.lockMessage}
              </p>
            )
          : section.items.map((item) => renderDesktopItem(item))}
      </div>
    );
  };

  return (
    <>
      {/* ─── Mobile overlay backdrop ─── */}
      <div
        className={cn(
          'fixed inset-0 z-40 bg-black/40 backdrop-blur-sm md:hidden transition-opacity duration-200',
          mobileOpen ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none',
        )}
        onClick={onMobileClose}
      />

      {/* ─── Mobile drawer ─── */}
      <aside
        className={cn(
          'fixed top-0 left-0 bottom-0 z-50 w-80 bg-white dark:bg-surface-900 shadow-2xl md:hidden flex flex-col transition-transform duration-300 ease-out',
          mobileOpen ? 'translate-x-0' : '-translate-x-full',
        )}
      >
        {/* Mobile header */}
        <div className="flex items-center justify-between min-h-[4rem] py-3 px-4 border-b border-surface-200 dark:border-surface-800">
          <div className="flex items-center gap-2 min-w-0">
            <DepartmentLogo department={department} className="w-8 h-8 shadow-md" />
            <div className="min-w-0">
              <p className="font-bold text-sm leading-tight text-[var(--text)] line-clamp-1">
                {formatDepartmentDisplayName(department?.name) || 'Department'}
              </p>
              <p className="mt-0.5 text-[11px] leading-snug text-[var(--text-muted)] line-clamp-1">
                {department?.institution || 'Institution'}
              </p>
            </div>
          </div>
          <button
            onClick={onMobileClose}
            className="p-2 rounded-lg text-surface-500 hover:bg-surface-100 dark:hover:bg-surface-800 transition-colors"
            aria-label="Close sidebar"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Mobile user profile */}
        {user && (
          <div className="px-4 py-4 border-b border-surface-100 dark:border-surface-800">
            <div className="flex items-center gap-3">
              <div className="w-10 h-10 rounded-full bg-primary-500 flex items-center justify-center text-white text-sm font-semibold shrink-0">
                {user.avatar ? (
                  <img
                    src={getMediaUrl(user.avatar) ?? undefined}
                    alt=""
                    className="w-full h-full rounded-full object-cover"
                  />
                ) : (
                  `${(user.firstName || '').charAt(0)}${(user.lastName || '').charAt(0)}`
                )}
              </div>
              <div className="min-w-0">
                <p className="text-sm font-semibold text-surface-900 dark:text-surface-100 truncate">
                  {user.firstName || 'User'} {user.lastName || ''}
                </p>
                <p className="text-xs text-surface-500 dark:text-surface-400 capitalize">
                  {activeRole.replace('_', ' ')}
                </p>
              </div>
            </div>
          </div>
        )}

        {/* Mobile navigation */}
        <nav className="flex-1 overflow-y-auto py-2 scrollbar-thin">
          {/* Dashboard (always visible) */}
          <NavLink
            to="/dashboard"
            onClick={onMobileClose}
            className={({ isActive }) =>
              cn(
                'flex items-center gap-3 px-4 py-3 mx-2 rounded-xl text-sm font-medium transition-colors',
                isActive
                  ? 'bg-primary-50 text-primary-600 dark:bg-primary-950/20 dark:text-primary-400'
                  : 'text-surface-700 dark:text-surface-300 hover:bg-surface-50 dark:hover:bg-surface-800',
              )
            }
          >
            <LayoutDashboard className="w-5 h-5 shrink-0" />
            Dashboard
          </NavLink>

          {isPendingApproval ? (
            <div className="px-6 py-8 text-center">
              <Clock className="w-8 h-8 mx-auto text-amber-400 mb-3" />
              <p className="text-sm font-semibold text-surface-700 dark:text-surface-200">Waiting for Approval</p>
              <p className="text-xs text-surface-400 dark:text-surface-500 mt-1">
                Only Dashboard, Profile &amp; Logout are available
              </p>
            </div>
          ) : (
            <>
              {/* Collapsible sections */}
              {(roleSections ?? mobileSections).map((section) => {
                const hasAccess = !section.roles || section.roles.some((r) => user?.roles.includes(r));
                const isExpanded = expandedSections.includes(section.key);
                const SectionIcon = section.icon;
                const showLocked = section.locked && !isAlumni;

                if (!hasAccess && !section.locked) return null;

                return (
                  <div key={section.key} className="mt-1">
                    <button
                      onClick={() => {
                        if (showLocked) return;
                        toggleSection(section.key);
                      }}
                      className={cn(
                        'flex items-center justify-between w-full px-4 py-2.5 mx-2 text-xs font-semibold uppercase tracking-widest rounded-lg transition-colors',
                        showLocked
                          ? 'text-surface-400 dark:text-surface-600 cursor-default'
                          : 'text-surface-500 dark:text-surface-400 hover:text-surface-700 dark:hover:text-surface-300 hover:bg-surface-50 dark:hover:bg-surface-800',
                      )}
                    >
                      <span className="flex items-center gap-2">
                        <SectionIcon className="h-4 w-4 shrink-0" aria-hidden="true" />
                        {section.title}
                        {showLocked && (
                          <span className="text-[10px] uppercase tracking-wider text-surface-400 dark:text-surface-500 ml-1 px-1.5 py-0.5 rounded bg-surface-100 dark:bg-surface-800">
                            Locked
                          </span>
                        )}
                      </span>
                      {!showLocked && (
                        <ChevronDown
                          className={cn('w-4 h-4 transition-transform duration-200', isExpanded && 'rotate-180')}
                        />
                      )}
                    </button>

                    {isExpanded && !showLocked && (
                      <div className="ml-6 pl-2 border-l-2 border-surface-200 dark:border-surface-700 space-y-0.5">
                        {section.items.map((item) => {
                          const Icon = item.icon;
                          return (
                            <NavLink
                              key={item.path}
                              to={departmentAdminPath(urlCode, item.path)}
                              onClick={onMobileClose}
                              className={({ isActive }) =>
                                cn(
                                  'flex items-center gap-3 px-3 py-2.5 rounded-lg text-sm transition-colors',
                                  isActive ||
                                    (item.label === 'Dues & Payments' &&
                                      (location.pathname.includes('/admin/duesmanagement') ||
                                        location.pathname.includes('/admin/transactions') ||
                                        location.pathname.includes('/admin/revenue-forecast')))
                                    ? 'bg-primary-50 text-primary-600 dark:bg-primary-950/20 dark:text-primary-400'
                                    : 'text-surface-600 dark:text-surface-400 hover:bg-surface-50 dark:hover:bg-surface-800 hover:text-surface-800 dark:hover:text-surface-200',
                                )
                              }
                            >
                              <Icon className="w-4 h-4 shrink-0" />
                              {item.label}
                            </NavLink>
                          );
                        })}
                        {section.locked && (
                          <p className="px-3 py-2 text-xs text-surface-400 dark:text-surface-500 italic">
                            {section.lockMessage}
                          </p>
                        )}
                      </div>
                    )}

                    {showLocked && (
                      <div className="ml-6 pl-2 border-l-2 border-surface-200 dark:border-surface-700 ml-6 pl-2">
                        <p className="px-3 py-2 text-xs text-surface-400 dark:text-surface-500 italic">
                          {section.lockMessage}
                        </p>
                      </div>
                    )}
                  </div>
                );
              })}
            </>
          )}
        </nav>

        {/* Mobile footer */}
        <div className="border-t border-surface-200 dark:border-surface-800 px-4 py-3 space-y-1">
          <NavLink
            to={roleProfilePath}
            onClick={onMobileClose}
            className={({ isActive }) =>
              cn(
                'flex items-center gap-3 px-3 py-2.5 rounded-lg text-sm font-medium transition-colors',
                isActive
                  ? 'bg-primary-50 text-primary-600 dark:bg-primary-950/20 dark:text-primary-400'
                  : 'text-surface-700 dark:text-surface-300 hover:bg-surface-50 dark:hover:bg-surface-800',
              )
            }
          >
            <User className="w-5 h-5 shrink-0" />
            Profile
          </NavLink>
          <button
            onClick={() => {
              logout();
              onMobileClose();
            }}
            className="flex items-center gap-3 w-full px-3 py-2.5 rounded-lg text-sm font-medium text-danger-600 hover:bg-danger-50 dark:text-danger-400 dark:hover:bg-danger-950/20 transition-colors"
          >
            <LogOut className="w-5 h-5 shrink-0" />
            Logout
          </button>
        </div>
      </aside>

      {/* ─── Desktop sidebar wrapper ─── */}
      <div
        className={cn(
          'hidden md:block shrink-0 h-full relative transition-[width] duration-300 ease-out',
          collapsed ? 'w-16' : 'w-72',
        )}
      >
        <aside
          onMouseEnter={() => {
            if (collapsed) setIsHovered(true);
          }}
          onMouseLeave={() => {
            if (collapsed) setIsHovered(false);
          }}
          className={cn(
            'hidden md:flex flex-col bg-white/95 dark:bg-surface-900/95 backdrop-blur-xl border-r border-surface-200 dark:border-surface-800 transition-all duration-300 ease-out h-full overflow-hidden',
            collapsed && !isHovered ? 'w-16 shadow-none' : 'w-72 shadow-2xl',
            collapsed && isHovered
              ? 'absolute top-0 left-0 bottom-0 z-40 shadow-2xl ring-1 ring-black/10 dark:ring-white/10'
              : 'relative',
          )}
        >
          <div
            className={cn(
              'min-h-[4rem] py-3 flex items-center justify-center border-b border-surface-200 dark:border-surface-800',
              isExpanded && 'md:justify-start md:px-6',
            )}
          >
            <div className={cn('flex items-center', isExpanded ? 'md:gap-2' : 'flex-col')}>
              <DepartmentLogo department={department} className="w-8 h-8 shadow-md" />
              {isExpanded && (
                <div className="hidden md:block min-w-0">
                  <p className="font-bold text-sm leading-tight text-[var(--text)] line-clamp-1">
                    {formatDepartmentDisplayName(department?.name) || 'Department'}
                  </p>
                  <p className="mt-0.5 text-[11px] leading-snug text-[var(--text-muted)] line-clamp-1">
                    {department?.institution || 'Institution'}
                  </p>
                </div>
              )}
            </div>
          </div>
          <nav className="flex-1 overflow-y-auto py-3 space-y-1 scrollbar-thin">
            {desktopSections ? (
              <>{desktopSections.map((section) => renderDesktopSection(section))}</>
            ) : (
              filteredItems.map((item) => renderDesktopItem(item))
            )}
          </nav>

          <div className={cn('border-t border-[var(--border)]/70', 'p-1.5', isExpanded && 'md:p-3')}>
            {isExpanded && (
              <div
                onClick={() => navigate(roleProfilePath)}
                role="button"
                tabIndex={0}
                className="hidden md:flex items-center gap-3 p-2.5 rounded-2xl bg-[var(--surface)] border border-[var(--border)]/70 mb-2 cursor-pointer hover:border-[#1a66d6] transition-all"
              >
                <div className="w-9 h-9 rounded-full bg-[#1a66d6] text-white flex items-center justify-center font-bold text-xs shrink-0 shadow-sm">
                  {user?.avatar ? (
                    <img
                      src={getMediaUrl(user.avatar) ?? undefined}
                      alt=""
                      className="w-full h-full rounded-full object-cover"
                    />
                  ) : (
                    `${(user?.firstName || 'A').charAt(0).toUpperCase()}${(user?.lastName || '').charAt(0).toUpperCase()}`
                  )}
                </div>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center justify-between gap-1">
                    <span className="font-bold text-xs text-[var(--text)] truncate">
                      {user?.fullName || `${user?.firstName || ''} ${user?.lastName || ''}`.trim() || 'User'}
                    </span>
                    <span className="rounded-full bg-blue-100 text-[#1a66d6] dark:bg-blue-950/60 dark:text-[#4f9bff] px-2 py-0.5 text-[9px] font-bold uppercase">
                      {activeRole === 'hod'
                        ? 'HOD'
                        : activeRole === 'delegated_admin' || activeRole === 'admin'
                          ? 'Admin'
                          : activeRole === 'exam_officer'
                            ? 'Exam Officer'
                            : activeRole === 'lecturer'
                              ? 'Staff'
                              : activeRole === 'class_rep'
                                ? 'Class rep'
                                : isBursar
                                  ? 'Bursar'
                                  : 'Student'}
                    </span>
                  </div>
                  <span className="text-[10px] text-[var(--text-muted)] block truncate mt-0.5">
                    {activeRole === 'hod'
                      ? 'Head of Department'
                      : activeRole === 'delegated_admin' || activeRole === 'admin'
                        ? 'Administrator'
                        : activeRole === 'exam_officer'
                          ? 'Exam Officer'
                          : activeRole === 'lecturer'
                            ? 'Lecturer'
                            : activeRole === 'class_rep'
                              ? 'Class representative'
                              : isBursar
                                ? 'Bursar'
                                : user?.matricNumber || 'Student'}
                  </span>
                </div>
              </div>
            )}

            <div className={cn('hidden md:flex items-center gap-1.5', !isExpanded && 'flex-col')}>
              <button
                onClick={() => {
                  setIsHovered(false);
                  onToggleCollapse();
                }}
                className={cn(
                  'flex items-center justify-center p-2 rounded-xl transition-all duration-150 text-[var(--text-muted)] hover:bg-[var(--surface)] hover:text-[var(--text)]',
                  isExpanded ? 'flex-1 gap-2 px-3 py-2 text-xs font-semibold' : 'w-full',
                )}
                title={collapsed ? (isHovered ? 'Pin sidebar open' : 'Expand') : 'Collapse'}
              >
                <ChevronLeft
                  className={cn(
                    'w-4 h-4 shrink-0 transition-transform duration-200',
                    collapsed && !isHovered && 'rotate-180',
                  )}
                />
                {isExpanded && <span>{collapsed ? 'Pin open' : 'Collapse'}</span>}
              </button>
              <button
                onClick={() => logout()}
                className={cn(
                  'flex items-center justify-center p-2 rounded-xl transition-all duration-150 text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-950/20',
                  isExpanded ? 'flex-1 gap-2 px-3 py-2 text-xs font-semibold' : 'w-full',
                )}
                title="Logout"
              >
                <LogOut className="w-4 h-4 shrink-0" />
                {isExpanded && <span>Logout</span>}
              </button>
            </div>
          </div>
        </aside>
      </div>
    </>
  );
};

export default Sidebar;
