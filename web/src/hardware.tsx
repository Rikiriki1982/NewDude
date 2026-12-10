// Icone dell'hardware: un disegno per famiglia di apparati, dedotta dal
// modello (UISP), dal ruolo UISP, dal tipo o in ultimo dal nome. Sono disegni
// originali in stile "prodotto" (plastica chiara, dettagli scuri), non
// immagini dei produttori.

export type Hw = 'dish' | 'round' | 'panel' | 'cpe' | 'sector' | 'router' | 'switch' | 'device'

export const hwLabel: Record<Hw, string> = {
  dish: 'Antenna a parabola con illuminatore', round: 'Antenna a disco', panel: 'Antenna a pannello',
  cpe: 'Antenna da esterno compatta', sector: 'Access point settoriale', router: 'Router', switch: 'Switch', device: 'Dispositivo',
}

// L'ordine conta: "wave ap" prima di "wave", "ltu rocket" prima di "ltu".
const byModel: [RegExp, Hw][] = [
  [/liteap|rocket|prism|sector|wave (ap|pico)|iso ?station|mantbox|netmetal/, 'sector'],
  [/nanostation|loco|bullet|powerstation|wave nano/, 'cpe'],
  [/nanobeam|wave (long|pro)|\bdisc\b/, 'round'],
  [/ltu|sxt|qrt/, 'panel'],
  [/litebeam|powerbeam|gigabeam|airfiber|lhg|dish/, 'dish'],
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

// Colori: corpo in plastica chiara, ombra, contorno, dettagli scuri, led.
const B = '#eef1f4', S = '#c3cad1', O = '#7d8894', D = '#46505b', L = '#3fb950'
const line = { stroke: O, strokeWidth: 0.8, strokeLinejoin: 'round' as const }

// Disegni 32x32.
const shapes: Record<Hw, React.ReactNode> = {
  // Parabola vista di tre quarti con braccio e illuminatore (tipo LiteBeam).
  dish: <>
    <path d="M14 26v4M10.5 30h7" stroke={D} strokeWidth={1.6} strokeLinecap="round" />
    <ellipse cx="11.5" cy="14" rx="7.5" ry="12" fill={B} {...line} />
    <ellipse cx="12.6" cy="14" rx="5.4" ry="9.4" fill={S} />
    <path d="M12.5 22.5C17 22 21 19 24 15.5" fill="none" stroke={D} strokeWidth={2} strokeLinecap="round" />
    <rect x="22" y="10.5" width="7.5" height="7.5" rx="2" fill={B} {...line} />
    <circle cx="25.75" cy="14.25" r="1.3" fill={D} />
  </>,
  // Disco piatto visto di fronte (tipo NanoBeam, Wave).
  round: <>
    <path d="M16 27v3M12.5 30h7" stroke={D} strokeWidth={1.6} strokeLinecap="round" />
    <circle cx="16" cy="14.5" r="12.5" fill={B} {...line} />
    <circle cx="16" cy="14.5" r="9.5" fill="none" stroke={S} strokeWidth={1.4} />
    <circle cx="16" cy="14.5" r="2.2" fill={S} />
    <circle cx="16" cy="24.2" r=".9" fill={L} />
  </>,
  // Pannello quadrato con bordo (tipo LTU).
  panel: <>
    <path d="M16 27v3M12.5 30h7" stroke={D} strokeWidth={1.6} strokeLinecap="round" />
    <rect x="3.5" y="2.5" width="25" height="24.5" rx="6" fill={B} {...line} />
    <rect x="7" y="6" width="18" height="17.5" rx="4" fill="none" stroke={S} strokeWidth={1.4} />
    <circle cx="16" cy="20.5" r=".9" fill={L} />
  </>,
  // Antenna alta e stretta con fianco in ombra e led (tipo NanoStation).
  cpe: <>
    <path d="M19 6l3-1.5v21L19 27z" fill={S} {...line} />
    <rect x="9" y="2.5" width="11" height="26" rx="4.5" fill={B} {...line} />
    <path d="M11.5 9h6" stroke={S} strokeWidth={1.2} strokeLinecap="round" />
    <circle cx="12.3" cy="24" r=".9" fill={L} /><circle cx="14.5" cy="24" r=".9" fill={L} /><circle cx="16.7" cy="24" r=".9" fill={S} />
  </>,
  // Settore: pannello alto che si allarga in cima, con la radio sotto (tipo LiteAP, Rocket Prism).
  sector: <>
    <path d="M10 2.5h12l-1.8 20h-8.4z" fill={B} {...line} />
    <path d="M13 6.5h6M13.3 10.5h5.4M13.6 14.5h4.8" stroke={S} strokeWidth={1.1} strokeLinecap="round" />
    <rect x="11" y="22" width="10" height="7.5" rx="1.8" fill={B} {...line} />
    <circle cx="13.6" cy="25.8" r=".9" fill={L} /><path d="M16 25.8h3" stroke={D} strokeWidth={1.2} strokeLinecap="round" />
  </>,
  // Router da tavolo di tre quarti, con porte e led.
  router: <>
    <path d="M3 13l5-5h21l-5 5z" fill={S} {...line} />
    <path d="M24 13l5-5v11l-5 5z" fill="#a7b0b9" {...line} />
    <rect x="3" y="13" width="21" height="11" rx="1.5" fill={B} {...line} />
    {[5.5, 9.5, 13.5].map(x => <rect key={x} x={x} y="17" width="3" height="3.5" rx=".4" fill={D} />)}
    <circle cx="19" cy="18.7" r=".9" fill={L} /><circle cx="21.3" cy="18.7" r=".9" fill={L} />
  </>,
  // Switch da armadio (1U) con due file di porte.
  switch: <>
    <rect x="1.5" y="10" width="29" height="12" rx="1.5" fill={B} {...line} />
    {[0, 1, 2, 3, 4, 5].flatMap(i => [11.5, 16.5].map(y => <rect key={`${i}${y}`} x={4 + i * 3.6} y={y} width="2.8" height="3.2" rx=".4" fill={D} />))}
    <circle cx="27" cy="13.2" r=".9" fill={L} /><circle cx="27" cy="18.5" r=".9" fill={L} />
  </>,
  // Apparato generico.
  device: <>
    <rect x="4" y="6" width="24" height="16" rx="2.5" fill={B} {...line} />
    <rect x="7" y="9" width="18" height="10" rx="1" fill={S} />
    <path d="M12 26.5h8M16 22v4.5" stroke={D} strokeWidth={1.6} strokeLinecap="round" />
  </>,
}

export function HwIcon({ hw, size = 22 }: { hw: Hw; size?: number }) {
  return (
    <svg className="hw-icon" width={size} height={size} viewBox="0 0 32 32" role="img" aria-label={hwLabel[hw]}>
      <title>{hwLabel[hw]}</title>{shapes[hw]}
    </svg>
  )
}
