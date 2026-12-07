#!/usr/bin/env python3
"""Build Edition's 1080p narrated promotional video from real UI screenshots.

When to use:
  Run after updating Edition's UI screenshots in docs/media/ or editing the
  narration in docs/promo/script.md to regenerate docs/media/edition-promo.mp4.

Requirements:
  - google-chrome (headless slide rendering with Newsreader + Inter fonts)
  - uvx / edge-tts (neural studio voiceover narration)
  - ffmpeg and ffprobe (1080p Ken Burns motion, crossfades, and audio mix)
"""

from __future__ import annotations

import argparse
import base64
import html
import json
import math
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_MEDIA_DIR = REPO_ROOT / "docs" / "media"
DEFAULT_OUTPUT = DEFAULT_MEDIA_DIR / "edition-promo.mp4"

VOICE = "en-US-AndrewNeural"
VOICE_RATE = "-2%"
FPS = 30
WIDTH = 1920
HEIGHT = 1080
XFADE_SEC = 0.45
TAIL_PAD_SEC = 0.70

SCENES = [
    {
        "id": "01-intro",
        "kind": "intro",
        "narration": (
            "Modern RSS gets noisy fast. Meet Edition: a self-hosted feed "
            "reader that turns overlapping coverage into one dated front "
            "page and cited briefings."
        ),
        "zoom_start": 1.00,
        "zoom_end": 1.03,
        "pan_x": 0.5,
        "pan_y": 0.5,
    },
    {
        "id": "02-front-page",
        "kind": "desktop_frame",
        "image": "edition-front-page.png",
        "title": "Dated Front Page",
        "subtitle": (
            "A dated edition assembled from your subscriptions, with "
            "sourced topic briefs and past editions."
        ),
        "narration": (
            "Edition assembles a dated front page from your subscriptions. "
            "Morning, afternoon, and evening editions recap recent "
            "coverage, with sourced briefs for each active topic and a "
            "picker to revisit earlier editions."
        ),
        "zoom_start": 1.00,
        "zoom_end": 1.04,
        "pan_x": 0.50,
        "pan_y": 0.35,
    },
    {
        "id": "02-clusters",
        "kind": "desktop_frame",
        "image": "edition-desktop.png",
        "title": "Multi-source story clusters",
        "subtitle": (
            "One neutral briefing with inline citations and original sources "
            "nested underneath."
        ),
        "narration": (
            "Instead of ten duplicate posts about the same announcement, "
            "Edition groups coverage into one briefing with inline "
            "citations, a lead preview, and the original sources nested right "
            "underneath."
        ),
        "zoom_start": 1.00,
        "zoom_end": 1.04,
        "pan_x": 0.55,
        "pan_y": 0.42,
    },
    {
        "id": "03-reading",
        "kind": "reading_frame",
        "image": "edition-reader-open.png",
        "title": "Keyboard-first triage and instant readability",
        "subtitle": (
            "Smart-page with J and K, expand sources inline, and softly dim "
            "noise without hiding chronology."
        ),
        "narration": (
            "Fly through your stream with J and K, tap right arrow to read any "
            "source inline with automatic readability extraction, and use plus "
            "or minus to boost topics or quietly dim noise without losing "
            "chronological order."
        ),
        "zoom_start": 1.03,
        "zoom_end": 1.00,
        "pan_x": 0.52,
        "pan_y": 0.55,
    },
    {
        "id": "04-topics",
        "kind": "desktop_frame",
        "image": "edition-custom-topics.png",
        "title": "Custom prompt-driven topics",
        "subtitle": (
            "Name a stream, describe what belongs in it, and Edition scans "
            "the last 14 days automatically."
        ),
        "narration": (
            "Edition discovers high-level topics automatically, and you can "
            "add your own streams with a name and a plain-English prompt. New "
            "custom topics scan your recent posts immediately and keep sorting "
            "everything that arrives."
        ),
        "zoom_start": 1.00,
        "zoom_end": 1.035,
        "pan_x": 0.50,
        "pan_y": 0.46,
    },
    {
        "id": "05-feeds-mobile",
        "kind": "dual_frame",
        "desktop_image": "edition-manage-feeds.png",
        "mobile_image": "edition-mobile.png",
        "title": "Organized by category, ready everywhere",
        "subtitle": (
            "Drag-and-drop categories, broken-feed triage, OPML, and mobile reading."
        ),
        "narration": (
            "Organize subscriptions by category, triage broken feeds in one "
            "click, import from FreshRSS or OPML, and read comfortably on "
            "desktop or mobile."
        ),
        "zoom_start": 1.02,
        "zoom_end": 1.00,
        "pan_x": 0.50,
        "pan_y": 0.50,
    },
    {
        "id": "06-outro",
        "kind": "outro",
        "narration": (
            "Single binary. Single Docker Compose. Open source. Run Edition "
            "on your own machine."
        ),
        "zoom_start": 1.00,
        "zoom_end": 1.025,
        "pan_x": 0.5,
        "pan_y": 0.5,
    },
]

FONT_LINKS = """
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600&family=Newsreader:ital,opsz,wght@0,6..72,400..600;1,6..72,400..500&display=swap">
"""

BASE_CSS = """
* { box-sizing: border-box; margin: 0; padding: 0; }
html, body {
  width: 1920px;
  height: 1080px;
  overflow: hidden;
  font-family: "Inter", -apple-system, BlinkMacSystemFont, sans-serif;
  -webkit-font-smoothing: antialiased;
  color: #111318;
  background: #f6f7f9;
}
.serif {
  font-family: "Newsreader", Georgia, serif;
}
.stage {
  position: relative;
  width: 1920px;
  height: 1080px;
  background: radial-gradient(circle at 50% 0%, #ffffff 0%, #f6f7f9 65%, #eef0f5 100%);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: space-between;
  padding: 44px 72px 46px;
}
.window {
  width: 1480px;
  height: 832px;
  background: #ffffff;
  border-radius: 18px;
  border: 1px solid #d7dce4;
  box-shadow:
    0 24px 60px rgba(17, 19, 24, 0.11),
    0 6px 18px rgba(17, 19, 24, 0.06);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.window-bar {
  height: 36px;
  background: #f6f7f9;
  border-bottom: 1px solid #e4e7ec;
  display: flex;
  align-items: center;
  padding: 0 16px;
  gap: 8px;
  flex-shrink: 0;
}
.dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  background: #d5dae2;
}
.window-url {
  margin-left: 14px;
  font-size: 13px;
  color: #61697a;
  letter-spacing: -0.005em;
}
.window-body {
  flex: 1;
  overflow: hidden;
  background: #ffffff;
}
.window-body img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: top center;
  display: block;
}
.caption {
  width: 1480px;
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 32px;
  padding-top: 22px;
}
.caption-title {
  font-family: "Newsreader", Georgia, serif;
  font-size: 38px;
  font-weight: 500;
  letter-spacing: -0.025em;
  color: #111318;
  white-space: nowrap;
}
.caption-sub {
  font-size: 21px;
  color: #4b5262;
  line-height: 1.4;
  text-align: right;
}
.keycaps {
  display: flex;
  align-items: center;
  gap: 20px;
  font-size: 17px;
  color: #4b5262;
}
.key-group {
  display: inline-flex;
  align-items: center;
  gap: 7px;
}
kbd {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 30px;
  height: 30px;
  padding: 0 8px;
  border-radius: 7px;
  border: 1px solid #cfd5df;
  background: #ffffff;
  box-shadow: 0 2px 0 #d7dce4;
  font-family: "Inter", sans-serif;
  font-size: 15px;
  font-weight: 600;
  color: #111318;
}
"""


def img_data_uri(path: Path) -> str:
    encoded = base64.b64encode(path.read_bytes()).decode("ascii")
    return f"data:image/png;base64,{encoded}"


def render_scene_html(scene: dict, media_dir: Path) -> str:
    kind = scene["kind"]
    if kind == "intro":
        body = """
        <div class="stage" style="justify-content:center; align-items:center; gap:0; background: linear-gradient(180deg, #ffffff 0%, #f6f7f9 100%);">
          <div style="position:absolute; inset:48px; border:1px solid #e4e7ec; border-radius:16px; pointer-events:none;"></div>
          <div style="display:flex; flex-direction:column; align-items:center; text-align:center; max-width:1100px;">
            <h1 class="serif" style="font-size:152px; font-weight:600; letter-spacing:-0.04em; line-height:0.98; color:#111318;">Edition</h1>
            <div style="width:68px; height:4px; border-radius:2px; background:#1d4ed8; margin:34px 0 32px;"></div>
            <p style="font-size:34px; font-weight:400; letter-spacing:-0.015em; color:#252a33; line-height:1.35;">
              Your RSS feeds, read like a morning edition.
            </p>
            <p style="margin-top:26px; font-size:21px; color:#596070; letter-spacing:0.01em;">
              Self-hosted &nbsp;·&nbsp; Multi-source briefings &nbsp;·&nbsp; Prompt-driven topics
            </p>
          </div>
        </div>
        """
    elif kind == "outro":
        body = """
        <div class="stage" style="justify-content:center; align-items:center; background:#ffffff;">
          <div style="position:absolute; inset:48px; border:1px solid #e4e7ec; border-radius:16px; pointer-events:none;"></div>
          <div style="display:flex; flex-direction:column; align-items:center; text-align:center;">
            <h1 class="serif" style="font-size:128px; font-weight:600; letter-spacing:-0.04em; line-height:1; color:#111318;">Edition</h1>
            <div style="width:64px; height:4px; border-radius:2px; background:#1d4ed8; margin:30px 0 28px;"></div>
            <p style="font-size:28px; font-weight:500; color:#252a33; letter-spacing:-0.01em;">
              Go &nbsp;·&nbsp; SQLite &nbsp;·&nbsp; Single Docker Compose
            </p>
            <p style="margin-top:28px; font-size:32px; font-weight:600; color:#1d4ed8; letter-spacing:-0.015em;">
              github.com/obra/edition
            </p>
          </div>
        </div>
        """
    elif kind == "desktop_frame":
        src = img_data_uri(media_dir / scene["image"])
        title = html.escape(scene["title"])
        subtitle = html.escape(scene["subtitle"])
        body = f"""
        <div class="stage">
          <div class="window">
            <div class="window-bar">
              <span class="dot"></span><span class="dot"></span><span class="dot"></span>
              <span class="window-url">edition.local</span>
            </div>
            <div class="window-body">
              <img src="{src}" alt="" />
            </div>
          </div>
          <div class="caption">
            <div class="caption-title">{title}</div>
            <div class="caption-sub">{subtitle}</div>
          </div>
        </div>
        """
    elif kind == "reading_frame":
        src = img_data_uri(media_dir / scene["image"])
        title = html.escape(scene["title"])
        body = f"""
        <div class="stage">
          <div class="window">
            <div class="window-bar">
              <span class="dot"></span><span class="dot"></span><span class="dot"></span>
              <span class="window-url">edition.local</span>
            </div>
            <div class="window-body">
              <img src="{src}" alt="" />
            </div>
          </div>
          <div class="caption">
            <div class="caption-title">{title}</div>
            <div class="keycaps">
              <span class="key-group"><kbd>j</kbd><kbd>k</kbd> Page &amp; step</span>
              <span class="key-group"><kbd>&rarr;</kbd> Read inline</span>
              <span class="key-group"><kbd>+</kbd> Boost</span>
              <span class="key-group"><kbd>-</kbd> Soft dim</span>
            </div>
          </div>
        </div>
        """
    elif kind == "dual_frame":
        desktop_src = img_data_uri(media_dir / scene["desktop_image"])
        mobile_src = img_data_uri(media_dir / scene["mobile_image"])
        title = html.escape(scene["title"])
        subtitle = html.escape(scene["subtitle"])
        body = f"""
        <div class="stage">
          <div style="width:1540px; height:832px; display:flex; align-items:center; justify-content:center; gap:44px;">
            <div class="window" style="width:1160px; height:790px;">
              <div class="window-bar">
                <span class="dot"></span><span class="dot"></span><span class="dot"></span>
                <span class="window-url">edition.local &middot; Manage feeds</span>
              </div>
              <div class="window-body">
                <img src="{desktop_src}" alt="" />
              </div>
            </div>
            <div style="width:356px; height:760px; border-radius:40px; padding:11px; background:#1c1f26; box-shadow:0 28px 64px rgba(17,19,24,0.22), 0 6px 18px rgba(17,19,24,0.12); flex-shrink:0;">
              <div style="width:100%; height:100%; border-radius:30px; overflow:hidden; background:#ffffff;">
                <img src="{mobile_src}" alt="" style="width:100%; height:100%; object-fit:cover; object-position:top center; display:block;" />
              </div>
            </div>
          </div>
          <div class="caption" style="width:1540px;">
            <div class="caption-title">{title}</div>
            <div class="caption-sub">{subtitle}</div>
          </div>
        </div>
        """
    else:
        raise ValueError(f"unknown scene kind: {kind}")

    return f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
{FONT_LINKS}
<style>{BASE_CSS}</style>
</head>
<body>{body}</body>
</html>
"""


def run_cmd(cmd: list[str], log_path: Path, step: str, timeout: int = 120) -> None:
    try:
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
    except subprocess.TimeoutExpired as exc:
        log_path.write_text(
            f"CMD: {' '.join(cmd)}\n\nTIMEOUT after {timeout}s\n\n"
            f"STDOUT:\n{exc.stdout or ''}\n\nSTDERR:\n{exc.stderr or ''}\n"
        )
        raise RuntimeError(f"{step} timed out after {timeout}s (log: {log_path})") from exc
    if proc.returncode != 0:
        log_path.write_text(
            f"CMD: {' '.join(cmd)}\n\nSTDOUT:\n{proc.stdout}\n\nSTDERR:\n{proc.stderr}\n"
        )
        raise RuntimeError(
            f"{step} failed (exit {proc.returncode}). Full log saved to {log_path}"
        )


def probe_duration(path: Path) -> float:
    out = subprocess.check_output(
        [
            "ffprobe",
            "-v",
            "error",
            "-show_entries",
            "format=duration",
            "-of",
            "default=noprint_wrappers=1:nokey=1",
            str(path),
        ],
        text=True,
    ).strip()
    return float(out)


def render_slides(chrome_bin: str, media_dir: Path, work_dir: Path) -> list[Path]:
    slides: list[Path] = []
    profile_dir = work_dir / "chrome-profile"
    profile_dir.mkdir(exist_ok=True)
    for scene in SCENES:
        html_path = work_dir / f"{scene['id']}.html"
        png_path = work_dir / f"{scene['id']}.png"
        html_path.write_text(render_scene_html(scene, media_dir), encoding="utf-8")
        run_cmd(
            [
                chrome_bin,
                "--headless=new",
                f"--user-data-dir={profile_dir}",
                "--ozone-platform=headless",
                f"--ozone-override-screen-size={WIDTH},{HEIGHT}",
                "--password-store=basic",
                "--use-mock-keychain",
                "--disable-dbus",
                "--noerrdialogs",
                "--no-first-run",
                "--no-default-browser-check",
                "--disable-extensions",
                "--disable-gpu",
                "--disable-dev-shm-usage",
                "--no-sandbox",
                "--hide-scrollbars",
                f"--window-size={WIDTH},{HEIGHT}",
                "--force-device-scale-factor=1",
                f"--screenshot={png_path}",
                html_path.as_uri(),
            ],
            work_dir / f"chrome-{scene['id']}.log",
            f"render slide {scene['id']}",
            timeout=30,
        )
        slides.append(png_path)
    return slides


def synthesize_narration(work_dir: Path) -> list[tuple[Path, float]]:
    audio_clips: list[tuple[Path, float]] = []
    for scene in SCENES:
        mp3_path = work_dir / f"{scene['id']}.mp3"
        run_cmd(
            [
                "uvx",
                "--from",
                "edge-tts",
                "edge-tts",
                "--voice",
                VOICE,
                f"--rate={VOICE_RATE}",
                "--text",
                scene["narration"],
                "--write-media",
                str(mp3_path),
            ],
            work_dir / f"tts-{scene['id']}.log",
            f"synthesize voiceover {scene['id']}",
        )
        duration = probe_duration(mp3_path)
        audio_clips.append((mp3_path, duration))
    return audio_clips


def build_scene_clip(
    scene: dict,
    slide_png: Path,
    duration_sec: float,
    out_mp4: Path,
    log_path: Path,
) -> None:
    frames = max(1, int(round(duration_sec * FPS)))
    z0 = scene["zoom_start"]
    z1 = scene["zoom_end"]
    px = scene["pan_x"]
    py = scene["pan_y"]
    # Upscale 2x before zoompan so subpixel zoom motion stays razor-smooth without jitter.
    zoom_expr = f"{z0:.4f}+({z1 - z0:.4f})*on/{max(frames - 1, 1)}"
    x_expr = f"(iw-iw/zoom)*{px:.3f}"
    y_expr = f"(ih-ih/zoom)*{py:.3f}"
    vf = (
        f"scale={WIDTH * 2}:{HEIGHT * 2}:flags=lanczos,"
        f"zoompan=z='{zoom_expr}':x='{x_expr}':y='{y_expr}':d={frames}:s={WIDTH}x{HEIGHT}:fps={FPS},"
        "format=yuv420p"
    )
    run_cmd(
        [
            "ffmpeg",
            "-y",
            "-i",
            str(slide_png),
            "-vf",
            vf,
            "-t",
            f"{duration_sec:.3f}",
            "-c:v",
            "libx264",
            "-preset",
            "medium",
            "-crf",
            "18",
            "-pix_fmt",
            "yuv420p",
            str(out_mp4),
        ],
        log_path,
        f"animate scene {scene['id']}",
    )


def assemble_video(
    clips: list[tuple[Path, float]],
    narrations: list[tuple[Path, float]],
    output_path: Path,
    work_dir: Path,
) -> dict:
    # Build xfade video chain.
    cmd = ["ffmpeg", "-y"]
    for clip_path, _ in clips:
        cmd += ["-i", str(clip_path)]
    for audio_path, _ in narrations:
        cmd += ["-i", str(audio_path)]

    n = len(clips)
    v_filters: list[str] = []
    # Compute start offset of each scene in the final timeline.
    scene_starts: list[float] = [0.0]
    offset = 0.0
    prev_label = "[0:v]"
    for i in range(1, n):
        prev_dur = clips[i - 1][1]
        offset += prev_dur - XFADE_SEC
        scene_starts.append(offset)
        out_label = f"[v{i}]" if i < n - 1 else "[vout]"
        v_filters.append(
            f"{prev_label}[{i}:v]xfade=transition=fade:duration={XFADE_SEC:.3f}:offset={offset:.3f}{out_label}"
        )
        prev_label = out_label

    total_duration = scene_starts[-1] + clips[-1][1]

    # Place each scene's narration cleanly 0.30s after the scene begins, mixed with a
    # subtle warm ambient harmonic pad underneath (-29 dB) so pauses feel natural.
    a_filters: list[str] = []
    voice_labels: list[str] = []
    for i in range(n):
        audio_input_idx = n + i
        delay_ms = int(round((scene_starts[i] + 0.30) * 1000))
        label = f"[a{i}]"
        a_filters.append(
            f"[{audio_input_idx}:a]aformat=sample_rates=48000:channel_layouts=stereo,"
            f"adelay={delay_ms}|{delay_ms},volume=1.0{label}"
        )
        voice_labels.append(label)

    a_filters.append(
        "".join(voice_labels)
        + f"amix=inputs={n}:normalize=0:dropout_transition=0[voice]"
    )

    # Gentle warm Cmaj9 harmonic pad (130.81, 196.00, 246.94, 293.66, 329.63 Hz)
    # low-passed cleanly and tucked softly underneath the voiceover.
    fade_out_start = max(0.0, total_duration - 2.2)
    a_filters.append(
        "aevalsrc=exprs="
        "'0.18*sin(2*PI*130.81*t)+0.14*sin(2*PI*196.00*t)+"
        "0.10*sin(2*PI*246.94*t)+0.09*sin(2*PI*293.66*t)+"
        "0.08*sin(2*PI*329.63*t)'"
        f":s=48000:c=stereo:d={total_duration:.3f},"
        "lowpass=f=680,"
        f"afade=t=in:st=0:d=1.4,afade=t=out:st={fade_out_start:.3f}:d=2.2,"
        "volume=0.055[bed]"
    )
    a_filters.append(
        "[voice][bed]amix=inputs=2:duration=first:normalize=0,"
        "alimiter=limit=0.92[aout]"
    )

    filter_complex = ";".join(v_filters + a_filters)
    output_path.parent.mkdir(parents=True, exist_ok=True)
    cmd += [
        "-filter_complex",
        filter_complex,
        "-map",
        "[vout]",
        "-map",
        "[aout]",
        "-t",
        f"{total_duration:.3f}",
        "-c:v",
        "libx264",
        "-preset",
        "slow",
        "-crf",
        "22",
        "-pix_fmt",
        "yuv420p",
        "-movflags",
        "+faststart",
        "-c:a",
        "aac",
        "-b:a",
        "128k",
        "-ar",
        "48000",
        str(output_path),
    ]
    run_cmd(cmd, work_dir / "ffmpeg-final.log", "assemble final video", timeout=300)
    return {
        "output": str(output_path),
        "duration_sec": round(total_duration, 2),
        "size_bytes": output_path.stat().st_size,
        "scenes": [
            {
                "id": SCENES[i]["id"],
                "start_sec": round(scene_starts[i], 2),
                "duration_sec": round(clips[i][1], 2),
                "voice_sec": round(narrations[i][1], 2),
            }
            for i in range(n)
        ],
    }


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Build Edition's 1080p narrated promotional video from docs/media screenshots."
    )
    parser.add_argument(
        "--media-dir",
        type=Path,
        default=DEFAULT_MEDIA_DIR,
        help=f"Directory holding source screenshots (default: {DEFAULT_MEDIA_DIR})",
    )
    parser.add_argument(
        "--output",
        type=Path,
        default=DEFAULT_OUTPUT,
        help=f"Destination MP4 path (default: {DEFAULT_OUTPUT})",
    )
    parser.add_argument(
        "--keep-work-dir",
        type=Path,
        default=None,
        help="Optional directory to keep intermediate slides and audio clips.",
    )
    args = parser.parse_args()

    chrome_bin = shutil.which("google-chrome") or shutil.which("chromium")
    if not chrome_bin:
        print("error: google-chrome or chromium not found on PATH", file=sys.stderr)
        return 1
    for tool in ("ffmpeg", "ffprobe", "uvx"):
        if not shutil.which(tool):
            print(f"error: {tool} not found on PATH", file=sys.stderr)
            return 1

    required_images = [
        "edition-desktop.png",
        "edition-reader-open.png",
        "edition-custom-topics.png",
        "edition-manage-feeds.png",
        "edition-mobile.png",
    ]
    for name in required_images:
        path = args.media_dir / name
        if not path.is_file():
            print(f"error: missing required screenshot: {path}", file=sys.stderr)
            return 1

    temp_ctx = None
    if args.keep_work_dir:
        work_dir = args.keep_work_dir
        work_dir.mkdir(parents=True, exist_ok=True)
    else:
        temp_ctx = tempfile.TemporaryDirectory(prefix="edition-promo-")
        work_dir = Path(temp_ctx.name)

    try:
        print("1/4 Rendering 1920x1080 slides with Chrome (Newsreader + Inter)...", flush=True)
        slides = render_slides(chrome_bin, args.media_dir, work_dir)

        print(f"2/4 Synthesizing neural narration ({VOICE})...", flush=True)
        narrations = synthesize_narration(work_dir)

        print("3/4 Animating smooth Ken Burns scene clips...", flush=True)
        clips: list[tuple[Path, float]] = []
        for scene, slide_png, (_, voice_dur) in zip(SCENES, slides, narrations):
            # Include 0.30s lead-in + narration + tail pause + xfade overlap cushion.
            extra = TAIL_PAD_SEC + XFADE_SEC
            if scene["id"] == "06-outro":
                extra = 1.6
            scene_dur = max(4.2, math.ceil((voice_dur + 0.30 + extra) * 10) / 10)
            clip_path = work_dir / f"{scene['id']}.mp4"
            build_scene_clip(
                scene,
                slide_png,
                scene_dur,
                clip_path,
                work_dir / f"ffmpeg-{scene['id']}.log",
            )
            clips.append((clip_path, scene_dur))

        print("4/4 Mixing narration, ambient pad, and crossfades into final MP4...", flush=True)
        summary = assemble_video(clips, narrations, args.output, work_dir)
        print(json.dumps(summary, indent=2), flush=True)
        return 0
    finally:
        if temp_ctx is not None:
            temp_ctx.cleanup()


if __name__ == "__main__":
    raise SystemExit(main())
