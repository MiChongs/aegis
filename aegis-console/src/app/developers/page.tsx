"use client";

import { GuideProvider } from "@/components/developers/guide/guide-context";
import { GuideHero, GuideRoadmap } from "@/components/developers/guide/guide-hero";
import { GuideMobileNav, GuideNav, useActiveSection } from "@/components/developers/guide/guide-layout";
import {
  AboutSections,
  ConfigStep,
  ErrorStep,
  FlowSection,
  FunctionSection,
  LaunchStep,
  LevelStep,
  LoginResultStep,
  MembershipSection,
  PrepareStep,
  ReferenceStep,
  SdkSection,
  SessionStep,
  SignInStep
} from "@/components/developers/guide/guide-sections";

/** 接入指南。章节顺序与编号以 guide-content.ts 的 GUIDE_PHASES 为准 */
export default function DevelopersGuidePage() {
  return (
    <GuideProvider>
      <GuideHero />
      <GuideRoadmap />
      <GuideBody />
    </GuideProvider>
  );
}

function GuideBody() {
  const active = useActiveSection();
  return (
    <div className="border-t">
      <GuideMobileNav active={active} />
      <div className="mx-auto w-full max-w-[1400px] gap-12 px-4 md:px-6 lg:grid lg:grid-cols-[184px_minmax(0,1fr)]">
        <GuideNav active={active} />
        <div className="min-w-0">
          <PrepareStep />
          <LevelStep />
          <ConfigStep />
          <SignInStep />
          <LoginResultStep />
          <SessionStep />
          <ReferenceStep />
          <ErrorStep />
          <LaunchStep />
          <SdkSection />
          <MembershipSection />
          <FunctionSection />
          <FlowSection />
          <AboutSections />
        </div>
      </div>
    </div>
  );
}
