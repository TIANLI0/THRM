export function formatProfileName(
  profile: { id?: string; name?: string } | null | undefined,
  t: (key: string) => string,
): string {
  const raw = profile?.name?.trim() ?? '';
  if (!raw || (profile?.id === 'default' && raw === '默认')) {
    return t('fanCurve.profiles.defaultName');
  }
  return profile?.name ?? '';
}
