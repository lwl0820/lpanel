<template>
<svg aria-hidden="true" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 640 556" fill="none">
  <defs>
    <linearGradient id="lid" x1="0" x2=".75" y1=".15" y2="1">
      <stop stop-color="#eefaf8"/><stop offset=".46" stop-color="#fff"/><stop offset="1" stop-color="#cceae2"/>
    </linearGradient>
    <linearGradient id="side">
      <stop stop-color="#52998c"/><stop offset=".08" stop-color="#9bcbc0"/><stop offset=".9" stop-color="#c4e9de"/><stop offset="1" stop-color="#a0d3c7"/>
    </linearGradient>
    <linearGradient id="front">
      <stop stop-color="#d4f3eb"/><stop offset=".12" stop-color="#f4fffa"/><stop offset=".9" stop-color="#e4f6ef"/><stop offset="1" stop-color="#abdad1"/>
    </linearGradient>
    <linearGradient id="bay">
      <stop stop-color="#264c4a"/><stop offset="1" stop-color="#092f31"/>
    </linearGradient>
    <linearGradient id="mark">
      <stop stop-color="#18b78f"/><stop offset="1" stop-color="#48deb0"/>
    </linearGradient>
    <filter id="shadow" x="-.5" y="-.5" width="2" height="2">
      <feGaussianBlur stdDeviation="16"/>
    </filter>
    <path id="top" d="M-142-4-10-74Q0-79 10-74L142-4Q150 0 142 4L10 74Q0 79-10 74L-142 4Q-150 0-142-4Z"/>
    <g id="slab">
      <path d="M0 76 146 0V46Q146 51 140 54L8 124Q4 126 0 126Z" fill="url(#side)"/>
      <path d="M0 76-146 0V46Q-146 51-140 54L-8 124Q-4 126 0 126Z" fill="url(#front)"/>
      <use xlink:href="#top" fill="url(#lid)" stroke="#faffff" stroke-width="1.5"/>
      <g transform="matrix(1 .53 0 1 -137 13)">
        <rect width="125" height="34" rx="6" fill="url(#bay)"/>
        <path d="M8 6V28M13 6V28M18 6V28M23 6V28M28 6V28M33 6V28M38 6V28M43 6V28M48 6V28M53 6V28" stroke="#55827a" stroke-width="2"/>
        <rect x="64" y="9" width="18" height="16" rx="2" fill="#0d2426" stroke="#54867c"/>
        <path d="M68 21H78" stroke="#a6c8b7" stroke-width="2"/>
        <circle cx="101" cy="17" r="3.2" fill="#7afec1"/>
        <circle cx="114" cy="17" r="3.2" fill="#f1d487"/>
      </g>
      <g transform="matrix(1 -.53 0 1 113 27)" stroke="#6fac9d" stroke-width="2">
        <path d="M0 0V28M5 0V28M10 0V28M15 0V28M20 0V28"/>
      </g>
    </g>
    <g id="spacer">
      <path d="M-133 4 0 74 133 4V33L0 103-133 33Z" fill="#18524b"/>
      <path d="M-133 22 0 92 133 22" stroke="#62efba" stroke-width="3"/>
    </g>
    <g id="tile">
      <use xlink:href="#top" transform="translate(0 18) scale(.38)" fill="#147361" opacity=".26" filter="url(#shadow)"/>
      <path d="M-55 0H55V10Q55 12 51 14L4 39Q0 41-4 39L-51 14Q-55 12-55 10Z" fill="#8fcbbc"/>
      <use xlink:href="#top" transform="scale(.38)" fill="url(#lid)" stroke="#fff" stroke-width="3"/>
    </g>
    <g id="cube">
      <path d="M-17-9 0-18 17-9 0 0Z" fill="#95f9cd"/>
      <path d="M-17-9 0 0V21L-17 12Z" fill="#3ad3a7"/>
      <path d="M17-9 0 0V21L17 12Z" fill="#158f74"/>
    </g>
  </defs>
  <g stroke="#7fbfaf" stroke-width="1.4" stroke-linejoin="round">
    <path d="M82 322 244 236M195 306 65 237 131 202M431 249 548 187 483 153M475 344 411 378 411 424 332 466 222 407"/>
    <path d="M277 376 160 438 87 399M363 336 535 427 608 388 530 347 575 323M244 223 109 151 236 84" stroke-dasharray="5 5"/>
    <path d="M378 202 465 156 399 121 461 88M273 277 176 328 236 360 138 412"/>
  </g>
  <g fill="#17a589">
    <ellipse cx="138" cy="412" rx="5" ry="3"/><ellipse cx="236" cy="84" rx="5" ry="3"/>
    <ellipse cx="87" cy="399" rx="5" ry="3"/><ellipse cx="548" cy="187" rx="5" ry="3"/>
    <ellipse cx="608" cy="388" rx="5" ry="3"/><ellipse cx="332" cy="466" rx="5" ry="3"/>
  </g>
  <g transform="translate(320 307)">
    <use xlink:href="#top" y="50" transform="scale(1.1)" fill="#13544c" opacity=".26" filter="url(#shadow)"/>
    <use xlink:href="#top" transform="translate(0 47) scale(1.21)" stroke="#1ba587" opacity=".5"/>
    <use xlink:href="#top" transform="translate(0 37) scale(1.1)" fill="#82d4b8" opacity=".45" stroke="#fff"/>
    <use xlink:href="#top" transform="translate(0 20) scale(1.04)" fill="#17594c" opacity=".55"/>
    <use xlink:href="#slab" y="-28"/>
    <use xlink:href="#spacer" y="-94"/>
    <use xlink:href="#slab" y="-94"/>
    <use xlink:href="#spacer" y="-160"/>
    <use xlink:href="#slab" y="-160"/>
    <g transform="translate(0 -173)">
      <path d="M-43 0 0-22 43 0 0 22Z" fill="url(#mark)"/>
      <path d="M-43 8 0 30 43 8V17L0 39-43 17Z" fill="#089977"/>
      <path d="M-43 24 0 46 43 24V30L0 52-43 30Z" fill="#17574c"/>
    </g>
  </g>
  <g transform="translate(82 322)">
    <use xlink:href="#tile"/>
    <path d="M-28-3-17-9-4-8 1-12 24-1 0 13Z" fill="#128469"/>
    <path d="M-28-3 0 10 29-5 0 14Z" fill="#5adeb0"/>
  </g>
  <g transform="translate(530 344)">
    <use xlink:href="#tile"/>
    <g stroke="#18836e" stroke-width="2.4">
      <ellipse rx="26" ry="14"/><path d="M-26 0H26M0-14Q26 0 0 14-26 0 0-14Z"/>
    </g>
  </g>
  <use xlink:href="#cube" x="128" y="188"/>
  <use xlink:href="#cube" x="462" y="73"/>
  <use xlink:href="#cube" x="216" y="389"/>
  <use xlink:href="#cube" transform="translate(554 224) scale(.54)"/>
  <use xlink:href="#cube" transform="translate(460 427) scale(.62)"/>
</svg>
</template>
