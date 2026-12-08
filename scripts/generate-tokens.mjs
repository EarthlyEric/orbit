import fs from "node:fs";
import path from "node:path";
import Ajv2020 from "ajv/dist/2020.js";

const tokenPath = "design/mocha.tokens.json";
const schemaPath = "design/mocha.tokens.schema.json";
const tokens = JSON.parse(fs.readFileSync(tokenPath, "utf8"));
const schema = JSON.parse(fs.readFileSync(schemaPath, "utf8"));
const validate = new Ajv2020({ allErrors: true, strict: true, strictRequired: false }).compile(schema);

if (!validate(tokens)) {
  for (const error of validate.errors ?? []) {
    console.error(`Token schema: ${error.instancePath || "/"} ${error.message}`);
  }
  process.exit(1);
}

const kebab = (value) => value.replace(/[A-Z]/g, (character) => `-${character.toLowerCase()}`);
const upperHex = (value) => value.slice(1).toUpperCase();

function readReference(reference) {
  return reference
    .slice(1, -1)
    .split(".")
    .reduce((value, key) => {
      if (value === undefined || value === null || !(key in value)) {
        throw new Error(`Unknown token reference: ${reference}`);
      }
      return value[key];
    }, tokens);
}

function resolve(value, seen = new Set()) {
  if (typeof value !== "string" || !value.startsWith("{")) return value;
  if (seen.has(value)) throw new Error(`Cyclic token reference: ${[...seen, value].join(" -> ")}`);
  return resolve(readReference(value), new Set([...seen, value]));
}

function hexChannels(hex) {
  const value = resolve(hex);
  return [
    Number.parseInt(value.slice(1, 3), 16),
    Number.parseInt(value.slice(3, 5), 16),
    Number.parseInt(value.slice(5, 7), 16),
  ];
}

function composite(base, alpha, over) {
  const foreground = hexChannels(base);
  const background = hexChannels(over);
  const channels = foreground.map((channel, index) =>
    Math.round(channel * alpha + background[index] * (1 - alpha)),
  );
  return `#${channels.map((channel) => channel.toString(16).padStart(2, "0")).join("")}`;
}

function resolvedHex(value) {
  if (typeof value === "string") return resolve(value);
  if (value.over) return composite(value.base, value.alpha, value.over);
  return resolve(value.base);
}

function cssColor(value) {
  if (typeof value === "string" || value.over) return resolvedHex(value);
  const [red, green, blue] = hexChannels(value.base);
  return `rgba(${red}, ${green}, ${blue}, ${value.alpha})`;
}

function kotlinColor(value) {
  return `Color(0xFF${upperHex(resolvedHex(value))})`;
}

function relativeLuminance(value) {
  return hexChannels(value)
    .map((channel) => channel / 255)
    .map((channel) => channel <= 0.04045
      ? channel / 12.92
      : ((channel + 0.055) / 1.055) ** 2.4)
    .reduce((sum, channel, index) => sum + channel * [0.2126, 0.7152, 0.0722][index], 0);
}

function contrastRatio(foreground, background) {
  const foregroundLuminance = relativeLuminance(resolvedHex(foreground));
  const backgroundLuminance = relativeLuminance(resolvedHex(background));
  const lighter = Math.max(foregroundLuminance, backgroundLuminance);
  const darker = Math.min(foregroundLuminance, backgroundLuminance);
  return (lighter + 0.05) / (darker + 0.05);
}

// Material3 1.3.2 exposes these 36 slots on ColorScheme/darkColorScheme.
const composeMaterialColorKeys = [
  "primary",
  "onPrimary",
  "primaryContainer",
  "onPrimaryContainer",
  "inversePrimary",
  "secondary",
  "onSecondary",
  "secondaryContainer",
  "onSecondaryContainer",
  "tertiary",
  "onTertiary",
  "tertiaryContainer",
  "onTertiaryContainer",
  "background",
  "onBackground",
  "surface",
  "onSurface",
  "surfaceVariant",
  "onSurfaceVariant",
  "surfaceTint",
  "inverseSurface",
  "inverseOnSurface",
  "error",
  "onError",
  "errorContainer",
  "onErrorContainer",
  "outline",
  "outlineVariant",
  "scrim",
  "surfaceBright",
  "surfaceDim",
  "surfaceContainer",
  "surfaceContainerHigh",
  "surfaceContainerHighest",
  "surfaceContainerLow",
  "surfaceContainerLowest",
];

// Fixed roles are part of the shared MD3 token contract, but are not exposed by
// the locked Compose Material3 1.3.2 ColorScheme API.
const fixedMaterialColorKeys = [
  "primaryFixed",
  "primaryFixedDim",
  "onPrimaryFixed",
  "onPrimaryFixedVariant",
  "secondaryFixed",
  "secondaryFixedDim",
  "onSecondaryFixed",
  "onSecondaryFixedVariant",
  "tertiaryFixed",
  "tertiaryFixedDim",
  "onTertiaryFixed",
  "onTertiaryFixedVariant",
];

const materialColorKeys = [...composeMaterialColorKeys, ...fixedMaterialColorKeys];

for (const key of materialColorKeys) {
  if (!(key in tokens.semantic)) throw new Error(`Missing Material ColorScheme token: semantic.${key}`);
}

const contrastPairs = [
  ["onPrimary", "primary"],
  ["onPrimaryContainer", "primaryContainer"],
  ["onSecondary", "secondary"],
  ["onSecondaryContainer", "secondaryContainer"],
  ["onTertiary", "tertiary"],
  ["onTertiaryContainer", "tertiaryContainer"],
  ["onBackground", "background"],
  ["onSurface", "surface"],
  ["onSurfaceVariant", "surfaceVariant"],
  ["inverseOnSurface", "inverseSurface"],
  ["onError", "error"],
  ["onErrorContainer", "errorContainer"],
  ["onPrimaryFixed", "primaryFixed"],
  ["onPrimaryFixedVariant", "primaryFixedDim"],
  ["onSecondaryFixed", "secondaryFixed"],
  ["onSecondaryFixedVariant", "secondaryFixedDim"],
  ["onTertiaryFixed", "tertiaryFixed"],
  ["onTertiaryFixedVariant", "tertiaryFixedDim"],
  ["onSuccess", "success"],
  ["onSuccessContainer", "successContainer"],
  ["onWarning", "warning"],
  ["onWarningContainer", "warningContainer"],
  ["onInfo", "info"],
  ["onInfoContainer", "infoContainer"],
];
for (const [foreground, background] of contrastPairs) {
  const ratio = contrastRatio(tokens.semantic[foreground], tokens.semantic[background]);
  if (ratio < 4.5) {
    throw new Error(
      `WCAG AA contrast failure: semantic.${foreground} / semantic.${background} = ${ratio.toFixed(2)}:1`,
    );
  }
}

const css = ["/* Generated from design/mocha.tokens.json; do not edit. */", ":root {"];
for (const [key, value] of Object.entries(tokens.semantic)) {
  css.push(`  --color-${kebab(key)}: ${cssColor(value)};`);
}
for (const [key, value] of Object.entries(tokens.shape)) {
  css.push(`  --shape-${kebab(key)}: ${value}px;`);
}
for (const [key, value] of Object.entries(tokens.spacing)) {
  css.push(`  --spacing-${kebab(key)}: ${value}px;`);
}
for (const [key, value] of Object.entries(tokens.stateLayer)) {
  css.push(
    `  --state-layer-${kebab(key)}-color: ${resolvedHex(value)};`,
    `  --state-layer-${kebab(key)}-alpha: ${value.alpha};`,
    `  --state-layer-${kebab(key)}: ${cssColor(value)};`,
  );
}
for (const [key, value] of Object.entries(tokens.motion)) {
  if (key.endsWith("Ms")) css.push(`  --motion-${kebab(key)}: ${value}ms;`);
}
for (const [key, value] of Object.entries(tokens.mapOverlays.motionStateColors)) {
  css.push(`  --motion-state-${kebab(key)}: ${resolvedHex(value)};`);
}
for (const [key, value] of Object.entries(tokens.mapOverlays.freshnessColors)) {
  css.push(`  --freshness-${kebab(key)}: ${resolvedHex(value)};`);
}
css.push(
  `  --font-family: "${tokens.typography.fontFamily}", ${tokens.typography.fallback};`,
  `  --body-line-height: ${tokens.typography.bodyLineHeight};`,
  `  --web-touch-target: ${tokens.accessibility.webPreferredTouchTargetPx}px;`,
);
for (const [name, values] of Object.entries(tokens.typography.typeScale)) {
  for (const [key, value] of Object.entries(values)) {
    css.push(`  --type-${kebab(name)}-${kebab(key)}: ${value}px;`);
  }
}
css.push("}", "");

const colorKt = [
  "// Generated from design/mocha.tokens.json; do not edit.",
  "package dev.orbit.selfhosted.core.design",
  "",
  "import androidx.compose.material3.darkColorScheme",
  "import androidx.compose.ui.graphics.Color",
  "",
  "val OrbitColors = darkColorScheme(",
  ...composeMaterialColorKeys.map((key) => `    ${key} = ${kotlinColor(tokens.semantic[key])},`),
  ")",
  "",
  "object OrbitFixedColors {",
  ...fixedMaterialColorKeys.map((key) => `    val ${key} = ${kotlinColor(tokens.semantic[key])}`),
  "}",
  "",
  "object OrbitStatusColors {",
  ...["success", "onSuccess", "successContainer", "onSuccessContainer", "warning", "onWarning", "warningContainer", "onWarningContainer", "info", "onInfo", "infoContainer", "onInfoContainer"]
    .map((key) => `    val ${key} = ${kotlinColor(tokens.semantic[key])}`),
  "}",
  "",
  "object OrbitStateLayers {",
  ...Object.entries(tokens.stateLayer).flatMap(([key, value]) => [
    `    val ${key}Color = ${kotlinColor(value)}`,
    `    const val ${key}Alpha = ${value.alpha}f`,
  ]),
  `    val scrimColor = ${kotlinColor(tokens.semantic.scrim)}`,
  `    const val scrimAlpha = ${tokens.semantic.scrim.alpha}f`,
  "}",
  "",
  "object OrbitMotionColors {",
  ...Object.entries(tokens.mapOverlays.motionStateColors)
    .map(([key, value]) => `    val ${key} = ${kotlinColor(value)}`),
  "}",
  "",
  "object OrbitFreshnessColors {",
  ...Object.entries(tokens.mapOverlays.freshnessColors)
    .map(([key, value]) => `    val ${key} = ${kotlinColor(value)}`),
  "}",
  "",
];

const shapeKt = [
  "// Generated from design/mocha.tokens.json; do not edit.",
  "package dev.orbit.selfhosted.core.design",
  "",
  "import androidx.compose.foundation.shape.RoundedCornerShape",
  "import androidx.compose.material3.Shapes",
  "import androidx.compose.ui.unit.dp",
  "",
  "val OrbitShapes = Shapes(",
  `    extraSmall = RoundedCornerShape(${tokens.shape.small}.dp),`,
  `    small = RoundedCornerShape(${tokens.shape.small}.dp),`,
  `    medium = RoundedCornerShape(${tokens.shape.medium}.dp),`,
  `    large = RoundedCornerShape(${tokens.shape.large}.dp),`,
  `    extraLarge = RoundedCornerShape(${tokens.shape.extraLarge}.dp),`,
  ")",
  "",
  `val OrbitPillShape = RoundedCornerShape(${tokens.shape.pill}.dp)`,
  "",
  "object OrbitSpacing {",
  ...Object.entries(tokens.spacing).map(([key, value]) => `    val ${key} = ${value}.dp`),
  `    val minTouchTarget = ${tokens.accessibility.androidMinTouchTargetDp}.dp`,
  "}",
  "",
  "object OrbitInteraction {",
  `    const val sosHoldDurationMillis = ${tokens.interaction.sosHoldDuration.value}L`,
  `    val sosCancelSlop = ${resolve(tokens.interaction.sosCancelSlop)}.dp`,
  `    const val notificationBadgeMax = ${tokens.interaction.notificationBadgeMax}`,
  "}",
  "",
  "object OrbitMotion {",
  ...Object.entries(tokens.motion)
    .filter(([key]) => key.endsWith("Ms"))
    .map(([key, value]) => `    const val ${key} = ${value}`),
  "}",
  "",
];

const typeScale = tokens.typography.typeScale;
const style = (tokenName) => {
  const value = typeScale[tokenName];
  return `TextStyle(fontFamily = OrbitFontFamily, fontSize = ${value.fontSize}.sp, lineHeight = ${value.lineHeight}.sp)`;
};
const typographySlots = {
  displayLarge: "headlineLarge",
  displayMedium: "headlineLarge",
  displaySmall: "headlineLarge",
  headlineLarge: "headlineLarge",
  headlineMedium: "headlineSmall",
  headlineSmall: "headlineSmall",
  titleLarge: "titleLarge",
  titleMedium: "titleMedium",
  titleSmall: "titleMedium",
  bodyLarge: "bodyLarge",
  bodyMedium: "bodyMedium",
  bodySmall: "bodyMedium",
  labelLarge: "labelLarge",
  labelMedium: "labelLarge",
  labelSmall: "labelSmall",
};
const typeKt = [
  "// Generated from design/mocha.tokens.json; do not edit.",
  "package dev.orbit.selfhosted.core.design",
  "",
  "import androidx.compose.material3.Typography",
  "import androidx.compose.ui.text.TextStyle",
  "import androidx.compose.ui.text.font.FontFamily",
  "import androidx.compose.ui.unit.sp",
  "",
  "// Android's sans-serif CJK fallback is used when Noto Sans TC is supplied by the system.",
  "val OrbitFontFamily = FontFamily.SansSerif",
  "",
  "val OrbitTypography = Typography(",
  ...Object.entries(typographySlots).map(([slot, tokenName]) => `    ${slot} = ${style(tokenName)},`),
  ")",
  "",
];

const androidColors = [
  "<!-- Generated from design/mocha.tokens.json; do not edit. -->",
  "<resources>",
  ...materialColorKeys.map((key) => `    <color name="orbit_${kebab(key).replaceAll("-", "_")}">${resolvedHex(tokens.semantic[key])}</color>`),
  "</resources>",
  "",
];

const mapStyle = tokens.mapStyle.map(({ color, ...entry }) => ({
  ...entry,
  stylers: [{ color: resolvedHex(color) }],
}));
const mapManifest = {
  generatedFrom: tokenPath,
  tokenVersion: tokens.version,
  entries: tokens.mapStyle.map((entry, index) => ({
    index,
    featureType: entry.featureType ?? "all",
    elementType: entry.elementType,
    token: entry.color,
    resolved: resolvedHex(entry.color),
  })),
};

const outputs = [
  ["console/src/design-system/tokens.css", css.join("\n")],
  ["android/app/src/main/java/dev/orbit/selfhosted/core/design/Color.kt", colorKt.join("\n")],
  ["android/app/src/main/java/dev/orbit/selfhosted/core/design/Shape.kt", shapeKt.join("\n")],
  ["android/app/src/main/java/dev/orbit/selfhosted/core/design/Type.kt", typeKt.join("\n")],
  ["android/app/src/main/res/values/mocha_tokens.xml", androidColors.join("\n")],
  ["android/app/src/main/res/raw/map_style_dark.json", `${JSON.stringify(mapStyle, null, 2)}\n`],
  ["design/generated/map-style-resolution.json", `${JSON.stringify(mapManifest, null, 2)}\n`],
];
const obsoleteOutputs = [
  "android/app/src/main/java/dev/orbit/selfhosted/core/design/OrbitTokens.kt",
];

let failed = false;
const check = process.argv.includes("--check");
for (const [file, contents] of outputs) {
  if (check) {
    if (!fs.existsSync(file) || fs.readFileSync(file, "utf8") !== contents) {
      console.error(`Token drift: ${file}`);
      failed = true;
    }
  } else {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, contents);
    console.log(`Generated ${file}`);
  }
}
for (const file of obsoleteOutputs) {
  if (check && fs.existsSync(file)) {
    console.error(`Obsolete generated file: ${file}`);
    failed = true;
  } else if (!check && fs.existsSync(file)) {
    fs.unlinkSync(file);
    console.log(`Removed ${file}`);
  }
}
if (failed) process.exit(1);
