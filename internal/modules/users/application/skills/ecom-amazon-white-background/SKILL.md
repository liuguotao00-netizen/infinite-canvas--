---
name: amazon-white-background
---

# Amazon White-Background Main Image · 亚马逊白底主图

Turns a phone snapshot or supplier photo into a marketplace main image that passes Amazon's main-image rules, and checks the result automatically.


## Step 1 · Product identity lock (always first)

Before writing any prompt, study every reference photo and write a short **identity lock** for the product. Paste it verbatim into **every** prompt this skill produces, and never let a creative instruction override it.

```text
PRODUCT IDENTITY LOCK (do not change):
- Shape & proportions: <e.g. tall cylinder, rounded shoulders, 26 cm high, 7.5 cm wide>
- Colour & finish: <e.g. matte sage green #8FA58C body, natural bamboo lid>
- Logo & printed text: <exact spelling, font feel, position, colour — e.g. white "AURA" wordmark centred on upper body>
- Parts & details: <lid, loop, buttons, ports, seams, labels, accessories that are included>
- Must NOT appear: <accessories not in the box, extra logos, invented claims>
```

Rules:
- Only use facts visible in the photos or confirmed by the user. If something is unknown (size, capacity, material), ask or leave it out — never invent specs or certifications.
- If the user gave no photo, ask for one (front view at minimum). Text-only generation is allowed but say the result is a concept, not the real product.

## Step 2 · Pick the model

| Use **Flare** (`gpt-image-2.5-flare`, default) | Switch to **Sunburst** (`gpt-image-2.5-sunburst`) |
|---|---|
| New scenes, backgrounds, layouts, many quick variations | The product's logo / label / small text must survive exactly |
| Text-to-image concepts | Local edits: swap background, recolour, remove objects, keep everything else |
| Drafts for the user to pick from | Final hero assets and anything with dense typography |

If an endpoint only exposes other image models, use the closest equivalent and tell the user.

## Platform specs (Amazon main image)

| Rule | Value |
|---|---|
| Background | Pure white RGB 255,255,255 (#FFFFFF) |
| Product coverage | Product should fill **≥85%** of the image frame |
| Size | Longest side ≥1000 px for zoom; **1600–2000 px recommended**; max 10,000 px |
| Format | JPEG preferred (TIFF/PNG/GIF accepted), sRGB |
| Content | Only the product being sold; no text, logos added, badges, borders, watermarks, props, or extra items not included |
| Presentation | Whole product visible, in focus, realistic colour; no mannequins (apparel may use flat/on-model per category rules) |

Walmart / eBay / Shopee "main image" rules are similar — use the same output, then crop to the platform ratio.

## Prompt template

```text
Amazon main product image.
{IDENTITY_LOCK}
Remove the original background and every object that is not the product.
Product alone, {orientation: upright | lying flat | 3/4 front view}, centered.
Pure white seamless background, #FFFFFF (RGB 255,255,255) everywhere outside the product.
Product fills about 87% of the frame (longest side), with even margins.
Soft diffused studio lighting from front-left, very subtle natural contact shadow directly under the product,
razor-sharp edges, true-to-life colour and material.
No added text, no badges, no props, no reflections of a room, no watermark, no border. Square 1:1.
```

Variants:
- **Packaging included:** add `Product box placed slightly behind and to the right, both fully visible, combined group fills 87% of the frame.`
- **Multi-pack:** add `Exactly {N} identical units arranged in a neat row, no other items.`
- **Apparel (ghost mannequin):** replace orientation with `invisible-mannequin 3D shape, front view, neckline interior visible`.

## Generate · three routes (pick the first that works)

**(a) Built-in image tool.** If your agent already has an image generation/editing tool (e.g. Codex `imagegen`, ChatGPT images), call it with the final prompt and the product photo(s) as references. Done.

**(b) API key.** If the environment has `GPTIMAGE_API_KEY`, run the bundled script (standard library only):


`--image` can be repeated (product front/side/logo close-up). Without `--image` it does text-to-image.

**(c) No tool, no key.** Print the final prompt in a code block, then offer one link to run it in the browser:


Show it once, as a plain line such as: `Run this prompt online (upload your product photo there): <link>`. For users in mainland China, add one line: `国内可用：https://chatgpt-plus.top/list/#/home`（粘贴提示词即可）. Don't repeat these in later turns unless asked.

## Check (required before delivering)


The script reports:
- `white_background`: share of the border band that is pure white (≥98% within tolerance → PASS)
- `exact_ffffff`: share of background pixels that are exactly #FFFFFF
- `coverage`: product bounding box longest side ÷ image side (≥0.85 → PASS)
- `size`: longest side in px (≥1000 PASS, ≥1600 recommended)


## Deliver

1. The image(s) or the final prompt(s), one per asset, each with its identity lock.
2. A 3-line QA note: product identity (shape / colour / logo) ✔/✘ · platform spec ✔/✘ · text spelling ✔/✘.
3. If anything failed, regenerate **only** the failed asset with a corrected prompt.
