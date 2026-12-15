import searchIcon from '../../assets/search-icon.svg';
import { Input } from '../ui/input';

export function WelcomeBannerIntro() {
  return (
    <div className="flex min-w-0 flex-1 flex-col items-start gap-5 self-stretch p-2.5">
      <div className="flex flex-1 flex-col gap-[9px] text-deep-sapphire">
        <p className="text-xl font-bold">Welcome to Naira</p>
        <h1 className="text-[32px] font-bold">Your AI Hub Platform</h1>
        <p className="text-base font-medium">
          Discover, manage and connect your models, data and tools.
        </p>
      </div>
      <Input
        type="search"
        placeholder="Search assets, projects...."
        aria-label="Search assets and projects"
        startAdornment={<img src={searchIcon} alt="" className="-ml-2.5 max-w-none" />}
        className="h-9 w-[451px] max-w-full shrink-0 appearance-none rounded-md border border-alice-blue bg-white py-[5px] pr-2.5 pl-[45px] text-xs leading-6 shadow-none [color-scheme:light] focus-visible:border-[#1769E8] focus-visible:bg-white focus-visible:ring-0 placeholder:text-[rgba(152,166,187,0.75)] dark:bg-white md:text-xs"
      />
    </div>
  );
}
