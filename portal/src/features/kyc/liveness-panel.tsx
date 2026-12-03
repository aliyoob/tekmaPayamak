'use client';

import { Button, cn, FileDrop, formatCountdown, FormError, toast, toPersianDigits, useCountdown, WizardFooter } from '@tekma/ui';
import { Camera, CircleDot, FileVideo, Lightbulb, RotateCcw, ScanFace, Send, ShieldAlert, SunMedium, Upload, UserRound } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { isApiError } from '@/api/fetcher';
import { getCompleteLivenessUrl, useStartLiveness } from '@/api/generated/kyc/kyc';
import type { LivenessSession } from '@/api/generated/model';
import { kycErrorMessage } from './labels';
import { PanelHeader } from './panel-header';
import { useUpload } from './upload';

const RECORD_SECONDS = 5;
const MIME_CANDIDATES = ['video/webm;codecs=vp9,opus', 'video/webm;codecs=vp8,opus', 'video/webm', 'video/mp4'];

type Phase = 'intro' | 'camera' | 'recording' | 'recorded' | 'fallback' | 'failed';

function pickMime(): string | undefined {
  if (typeof MediaRecorder === 'undefined') return undefined;
  return MIME_CANDIDATES.find((m) => MediaRecorder.isTypeSupported?.(m));
}

/**
 * Level-2 liveness: start a session (a phrase to read), record a 5-second
 * selfie video with the camera (or a photo when recording is unsupported),
 * review it and upload with progress. Without a camera: a file input.
 */
export function LivenessPanel({ onDone }: { onDone: (passed: boolean) => void }) {
  const [phase, setPhase] = useState<Phase>('intro');
  const [session, setSession] = useState<LivenessSession | null>(null);
  const [stream, setStream] = useState<MediaStream | null>(null);
  const [clip, setClip] = useState<{ blob: Blob; url: string; video: boolean } | null>(null);
  const [left, setLeft] = useState(RECORD_SECONDS);
  const [notice, setNotice] = useState<string | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const timer = useRef<ReturnType<typeof setInterval> | undefined>(undefined);
  const expiry = useCountdown(0);
  const upload = useUpload<LivenessSession>();
  const start = useStartLiveness({ mutation: { meta: { inlineErrors: true } } });

  const stopCamera = useCallback(() => {
    streamRef.current?.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    setStream(null);
  }, []);

  useEffect(
    () => () => {
      clearInterval(timer.current);
      streamRef.current?.getTracks().forEach((t) => t.stop());
    },
    [],
  );

  const openCamera = async () => {
    if (!navigator.mediaDevices?.getUserMedia) {
      setNotice('دوربین در این مرورگر در دسترس نیست؛ ویدیو یا عکس سلفی را بارگذاری کنید.');
      setPhase('fallback');
      return;
    }
    try {
      const s = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: 'user', width: { ideal: 720 }, height: { ideal: 960 } },
        audio: !!pickMime(),
      });
      streamRef.current = s;
      setStream(s);
      setNotice(null);
      setPhase('camera');
    } catch (e) {
      const denied = e instanceof DOMException && (e.name === 'NotAllowedError' || e.name === 'SecurityError');
      setNotice(denied ? 'اجازه دسترسی به دوربین داده نشد؛ ویدیو یا عکس سلفی را بارگذاری کنید.' : 'دوربین پیدا نشد؛ ویدیو یا عکس سلفی را بارگذاری کنید.');
      setPhase('fallback');
    }
  };

  const begin = (camera: boolean) =>
    start.mutate(undefined, {
      onSuccess: (s) => {
        setSession(s);
        expiry.restart(Math.max(0, Math.round((new Date(s.expiresAt).getTime() - Date.now()) / 1000)));
        // Show the phrase and the frame at once; the stream arrives when the browser grants the camera.
        setPhase(camera ? 'camera' : 'fallback');
        if (camera) void openCamera();
      },
      onError: (e) => {
        if (isApiError(e) && e.code === 'liveness_passed') onDone(true);
        else toast.error(kycErrorMessage(e));
      },
    });

  const record = () => {
    const s = streamRef.current;
    if (!s) return;
    const mime = pickMime();
    if (!mime) {
      // No MediaRecorder (older Safari): take a still photo instead.
      const v = videoRef.current;
      if (!v) return;
      const canvas = document.createElement('canvas');
      canvas.width = v.videoWidth || 720;
      canvas.height = v.videoHeight || 960;
      canvas.getContext('2d')?.drawImage(v, 0, 0, canvas.width, canvas.height);
      canvas.toBlob((b) => b && keep(b, false), 'image/jpeg', 0.9);
      return;
    }
    const chunks: Blob[] = [];
    const rec = new MediaRecorder(s, { mimeType: mime });
    rec.ondataavailable = (e) => e.data.size > 0 && chunks.push(e.data);
    rec.onstop = () => keep(new Blob(chunks, { type: mime.split(';')[0] }), true);
    rec.start(250);
    setLeft(RECORD_SECONDS);
    setPhase('recording');
    let n = RECORD_SECONDS;
    timer.current = setInterval(() => {
      n -= 1;
      setLeft(n);
      if (n <= 0) {
        clearInterval(timer.current);
        if (rec.state !== 'inactive') rec.stop();
      }
    }, 1000);
  };

  const keep = (blob: Blob, video: boolean) => {
    if (clip) URL.revokeObjectURL(clip.url);
    setClip({ blob, url: URL.createObjectURL(blob), video });
    setPhase('recorded');
  };

  const retake = () => {
    if (clip) URL.revokeObjectURL(clip.url);
    setClip(null);
    setPhase(streamRef.current ? 'camera' : 'fallback');
  };

  const send = async (file: Blob, name: string) => {
    if (!session) return;
    const form = new FormData();
    form.append('file', file instanceof File ? file : new File([file], name, { type: file.type }));
    try {
      const result = await upload.run(getCompleteLivenessUrl(session.id), form);
      stopCamera();
      if (result.status === 'passed') {
        toast.success('احراز چهره انجام شد.');
        onDone(true);
      } else setPhase('failed');
    } catch (e) {
      if (isApiError(e) && (e.code === 'liveness_expired' || e.code === 'liveness_completed')) {
        stopCamera();
        setSession(null);
        setClip(null);
        setPhase('intro');
      }
      setNotice(kycErrorMessage(e));
    }
  };

  // ------------------------------------------------------------------ views

  if (phase === 'failed') {
    return (
      <div className="flex flex-col items-center gap-4 py-6 text-center">
        <span className="grid size-16 place-items-center rounded-full bg-tone-rose-soft text-tone-rose">
          <ShieldAlert className="size-8" />
        </span>
        <h2 className="text-lg font-black">احراز چهره موفق نبود</h2>
        <p className="max-w-sm text-sm leading-7 text-muted-foreground">نگران نباشید؛ کارت ملی و سلفی را بارگذاری کنید تا کارشناس بررسی کند.</p>
        <Button onClick={() => onDone(false)}>
          <Upload />
          ادامه با مدارک
        </Button>
      </div>
    );
  }

  if (phase === 'intro' || !session) {
    return (
      <div className="flex flex-col gap-6">
        <PanelHeader icon={<ScanFace />} tone="violet" title="احراز چهره" subtitle="یک ویدیوی ۵ ثانیه‌ای از چهره‌تان؛ با عکس ثبت احوال مقایسه می‌شود." />
        <ol className="grid gap-3 sm:grid-cols-3">
          {[
            { icon: <Camera />, text: 'دوربین را باز کنید' },
            { icon: <CircleDot />, text: 'عدد را بلند بخوانید' },
            { icon: <Send />, text: 'ویدیو را بفرستید' },
          ].map((s, i) => (
            <li key={s.text} className="flex items-center gap-3 rounded-2xl border bg-muted/30 p-3.5 text-sm">
              <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-card text-tone-violet shadow-card [&_svg]:size-4">{s.icon}</span>
              <span>
                <span className="text-muted-foreground">{toPersianDigits(i + 1)}. </span>
                {s.text}
              </span>
            </li>
          ))}
        </ol>
        <FormError>{notice}</FormError>
        <WizardFooter>
          <Button variant="ghost" onClick={() => begin(false)} disabled={start.isPending}>
            <Upload />
            بارگذاری فایل
          </Button>
          <Button onClick={() => begin(true)} loading={start.isPending}>
            <Camera />
            شروع احراز چهره
          </Button>
        </WizardFooter>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-6">
      <PanelHeader
        icon={<ScanFace />}
        tone="violet"
        title="احراز چهره"
        end={
          <span
            className={cn(
              'rounded-full px-2.5 py-1 text-xs font-medium tabular-nums-fa',
              expiry.left < 60 ? 'bg-tone-rose-soft text-tone-rose' : 'bg-muted text-muted-foreground',
            )}
          >
            {formatCountdown(expiry.left)}
          </span>
        }
      />
      <div className="grid gap-5 md:grid-cols-2 md:items-center">
        <div className="flex flex-col gap-4">
          <div className="rounded-3xl border bg-linear-to-br from-tone-violet-soft to-primary-soft p-5 text-center">
            <p className="text-[0.8125rem] text-muted-foreground">در ویدیو این عدد را بلند بخوانید</p>
            <p dir="ltr" className="mt-3 text-3xl font-black tracking-[0.3em] whitespace-nowrap text-foreground tabular-nums-fa sm:text-4xl" aria-live="polite">
              {session.phrase.replace(/\s+/g, '')}
            </p>
          </div>
          <ul className="flex flex-col gap-2 text-[0.8125rem] text-muted-foreground">
            <li className="flex items-center gap-2">
              <SunMedium className="size-4 text-tone-orange" aria-hidden />
              نور کافی، روبه‌روی دوربین
            </li>
            <li className="flex items-center gap-2">
              <UserRound className="size-4 text-tone-sky" aria-hidden />
              صورت کامل در قاب، بدون عینک آفتابی و ماسک
            </li>
            <li className="flex items-center gap-2">
              <Lightbulb className="size-4 text-tone-green" aria-hidden />
              آرام و واضح بخوانید
            </li>
          </ul>
        </div>

        {phase === 'fallback' ? (
          <div className="flex flex-col gap-3">
            {notice && <p className="rounded-xl bg-tone-amber-soft px-3 py-2 text-xs leading-5">{notice}</p>}
            <FileDrop
              accept="video/webm,video/mp4,video/quicktime,image/jpeg,image/png"
              maxSize={25 * 1024 * 1024}
              onFiles={(f) => f[0] && void send(f[0], f[0].name)}
              onError={(m) => toast.error(m)}
              title={
                <>
                  ویدیو یا عکس سلفی را <span className="text-primary">انتخاب کنید</span>
                </>
              }
              hint="ویدیو تا ۲۵ مگابایت یا عکس JPG/PNG"
              disabled={upload.uploading}
            />
          </div>
        ) : (
          <div className="relative mx-auto aspect-[3/4] w-full max-w-xs overflow-hidden rounded-3xl bg-[oklch(0.2_0.03_266)] shadow-pop">
            {phase === 'recorded' && clip ? (
              clip.video ? (
                <video src={clip.url} controls playsInline className="size-full -scale-x-100 object-cover" />
              ) : (
                // eslint-disable-next-line @next/next/no-img-element
                <img src={clip.url} alt="عکس گرفته‌شده" className="size-full -scale-x-100 object-cover" />
              )
            ) : (
              <video
                ref={(el) => {
                  videoRef.current = el;
                  if (el && stream && el.srcObject !== stream) {
                    el.srcObject = stream;
                    void el.play().catch(() => undefined);
                  }
                }}
                muted
                playsInline
                autoPlay
                className="size-full -scale-x-100 object-cover"
                aria-label="تصویر دوربین"
              />
            )}
            {phase !== 'recorded' && (
              <span
                aria-hidden
                className="pointer-events-none absolute inset-x-[14%] top-[12%] bottom-[18%] rounded-[50%] border-2 border-dashed border-white/70"
              />
            )}
            {phase === 'camera' && !stream && (
              <span className="absolute inset-x-0 bottom-6 flex flex-col items-center gap-2 px-6 text-center text-xs leading-5 text-white/85" role="status">
                <Camera className="size-5 motion-safe:animate-pulse" aria-hidden />
                اجازه دسترسی به دوربین را بدهید
              </span>
            )}
            {phase === 'recording' && (
              <span
                className="absolute start-3 top-3 flex items-center gap-1.5 rounded-full bg-black/55 px-2.5 py-1 text-xs font-bold text-white tabular-nums-fa"
                role="status"
              >
                <span className="size-2 animate-pulse rounded-full bg-tone-rose" aria-hidden />
                {toPersianDigits(left)}
              </span>
            )}
            {upload.uploading && (
              <div className="absolute inset-x-0 bottom-0 bg-black/55 p-3" role="status" aria-label="در حال ارسال">
                <div className="h-1.5 overflow-hidden rounded-full bg-white/25">
                  <div className="h-full rounded-full bg-white transition-[width]" style={{ width: `${Math.round((upload.progress ?? 0) * 100)}%` }} />
                </div>
              </div>
            )}
          </div>
        )}
      </div>

      {notice && phase !== 'fallback' && <FormError>{notice}</FormError>}

      {phase !== 'fallback' && (
        <WizardFooter>
          {phase === 'recorded' ? (
            <Button variant="secondary" onClick={retake} disabled={upload.uploading}>
              <RotateCcw />
              دوباره
            </Button>
          ) : (
            <Button
              variant="ghost"
              onClick={() => {
                stopCamera();
                setPhase('fallback');
              }}
              disabled={phase === 'recording'}
            >
              <FileVideo />
              بارگذاری فایل
            </Button>
          )}
          {phase === 'recorded' && clip ? (
            <Button onClick={() => void send(clip.blob, clip.video ? 'liveness.webm' : 'liveness.jpg')} loading={upload.uploading}>
              <Send />
              ارسال
            </Button>
          ) : (
            <Button onClick={record} disabled={phase === 'recording' || !stream}>
              <CircleDot className={cn(phase === 'recording' && 'animate-pulse text-tone-rose')} />
              {phase === 'recording' ? 'در حال ضبط…' : pickMime() ? `ضبط ${toPersianDigits(RECORD_SECONDS)} ثانیه` : 'گرفتن عکس'}
            </Button>
          )}
        </WizardFooter>
      )}
    </div>
  );
}
