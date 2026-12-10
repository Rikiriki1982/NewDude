// Icone dell'hardware: una sagoma semplice per famiglia di apparati, dedotta
// dal modello (UISP), dal ruolo UISP, dal tipo o in ultimo dal nome.

export type Hw = 'dish' | 'panel' | 'cpe' | 'sector' | 'router' | 'switch' | 'device'

export const hwLabel: Record<Hw, string> = {
  dish: 'Antenna a parabola', panel: 'Antenna a pannello', cpe: 'Antenna da esterno compatta',
  sector: 'Access point settoriale', router: 'Router', switch: 'Switch', device: 'Dispositivo',
}

// L'ordine conta: "wave ap" prima di "wave", "ltu rocket" prima di "ltu".
const byModel: [RegExp, Hw][] = [
  [/liteap|rocket|prism|sector|wave (ap|pico)|iso ?station|mantbox|netmetal/, 'sector'],
  [/nanostation|loco|ltu lite|bullet|powerstation|wave nano/, 'cpe'],
  [/nanobeam|ltu|wave pro|sxt|qrt/, 'panel'],
  [/litebeam|powerbeam|gigabeam|airfiber|wave long|lhg|\bdisc\b|dish/, 'dish'],
  [/switch|edgeswitch|\bes-|usw|crs\d|css\d|s\d{4}/, 'switch'],
  [/router|edgerouter|\ber-|ccr|\brb|hex|hap|chateau|gateway/, 'router'],
]
const byRole: Record<string, Hw> = { ap: 'sector', station: 'cpe', ptp: 'dish', router: 'router', gateway: 'router', switch: 'switch' }
const byName: [RegExp, Hw][] = [
  [/(^|[^a-z])(sw|switch)([^a-z]|$)|huawei s\d|crs|css/, 'switch'],
  [/(^|[^a-z])ap\d*([^a-z]|$)/, 'sector'],
  [/(^|[^a-z])(ptp|ponte)([^a-z]|$)/, 'dish'],
  [/(^|[^a-z])(gw|router|ccr|rb)([^a-z]|$)/, 'router'],
]

export function hwOf(d: { model?: string | null; role?: string; kind?: string; name?: string }): Hw {
  const m = (d.model ?? '').toLowerCase(), n = (d.name ?? '').toLowerCase()
  return byModel.find(([re]) => m && re.test(m))?.[1] ?? (d.role ? byRole[d.role] : undefined)
    ?? byName.find(([re]) => re.test(n))?.[1] ?? (d.kind === 'mikrotik' ? 'router' : 'device')
}

// Disegni originali a linee, 24x24, nel colore del testo.
const shapes: Record<Hw, React.ReactNode> = {
  dish: <><path d="M9 3c-4 3-4 13 0 16M9 3v16" /><path d="M9 11h7" /><rect x="16" y="9.5" width="3" height="3" rx=".8" /><path d="M7 19v3M4.5 22h5" /></>,
  panel: <><rect x="5" y="3" width="14" height="14" rx="3" /><circle cx="12" cy="10" r="3.2" /><path d="M12 17v5M9 22h6" /></>,
  cpe: <><rect x="8.5" y="2" width="7" height="16" rx="3" /><path d="M10.8 14.5h2.4" /><path d="M12 18v4M9.5 22h5" /></>,
  sector: <><rect x="10" y="2.5" width="4" height="15" rx="1.5" /><path d="M6.5 6.5c-1.6 2-1.6 5 0 7M17.5 6.5c1.6 2 1.6 5 0 7M3.8 4.5c-2.6 3.4-2.6 7.6 0 11M20.2 4.5c2.6 3.4 2.6 7.6 0 11" /><path d="M12 17.5V22" /></>,
  router: <><rect x="3" y="10" width="18" height="8" rx="2" /><path d="M7 10V5M17 10V5" /><circle cx="7" cy="14" r=".9" /><circle cx="10" cy="14" r=".9" /><path d="M13.5 14h4" /></>,
  switch: <><rect x="2" y="7" width="20" height="10" rx="1.8" /><path d="M5 10.5h2M8.5 10.5h2M12 10.5h2M15.5 10.5h2M5 13.5h2M8.5 13.5h2M12 13.5h2M15.5 13.5h2" /></>,
  device: <><rect x="4" y="5" width="16" height="12" rx="2" /><path d="M8 21h8M12 17v4" /></>,
}

export function HwIcon({ hw, size = 18 }: { hw: Hw; size?: number }) {
  return (
    <svg className="hw-icon" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.6}
      strokeLinecap="round" strokeLinejoin="round" role="img" aria-label={hwLabel[hw]}>
      <title>{hwLabel[hw]}</title>{shapes[hw]}
    </svg>
  )
}
