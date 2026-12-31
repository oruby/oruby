# `def obj.x` and `def self.x` are public under `private` and `module_function`,
# also after more methods than OP_SDEF's operand can number
VIS = Object.new
class ManyPrivate
  private
  def m0; end; def m1; end; def m2; end; def m3; end; def m4; end; def m5; end; def m6; end; def m7; end; def m8; end; def m9; end
  def m10; end; def m11; end; def m12; end; def m13; end; def m14; end; def m15; end; def m16; end; def m17; end; def m18; end; def m19; end
  def m20; end; def m21; end; def m22; end; def m23; end; def m24; end; def m25; end; def m26; end; def m27; end; def m28; end; def m29; end
  def m30; end; def m31; end; def m32; end; def m33; end; def m34; end; def m35; end; def m36; end; def m37; end; def m38; end; def m39; end
  def m40; end; def m41; end; def m42; end; def m43; end; def m44; end; def m45; end; def m46; end; def m47; end; def m48; end; def m49; end
  def m50; end; def m51; end; def m52; end; def m53; end; def m54; end; def m55; end; def m56; end; def m57; end; def m58; end; def m59; end
  def m60; end; def m61; end; def m62; end; def m63; end; def m64; end; def m65; end; def m66; end; def m67; end; def m68; end; def m69; end
  def m70; end; def m71; end; def m72; end; def m73; end; def m74; end; def m75; end; def m76; end; def m77; end; def m78; end; def m79; end
  def m80; end; def m81; end; def m82; end; def m83; end; def m84; end; def m85; end; def m86; end; def m87; end; def m88; end; def m89; end
  def m90; end; def m91; end; def m92; end; def m93; end; def m94; end; def m95; end; def m96; end; def m97; end; def m98; end; def m99; end
  def m100; end; def m101; end; def m102; end; def m103; end; def m104; end; def m105; end; def m106; end; def m107; end; def m108; end; def m109; end
  def m110; end; def m111; end; def m112; end; def m113; end; def m114; end; def m115; end; def m116; end; def m117; end; def m118; end; def m119; end
  def m120; end; def m121; end; def m122; end; def m123; end; def m124; end; def m125; end; def m126; end; def m127; end; def m128; end; def m129; end
  def m130; end; def m131; end; def m132; end; def m133; end; def m134; end; def m135; end; def m136; end; def m137; end; def m138; end; def m139; end
  def m140; end; def m141; end; def m142; end; def m143; end; def m144; end; def m145; end; def m146; end; def m147; end; def m148; end; def m149; end
  def m150; end; def m151; end; def m152; end; def m153; end; def m154; end; def m155; end; def m156; end; def m157; end; def m158; end; def m159; end
  def m160; end; def m161; end; def m162; end; def m163; end; def m164; end; def m165; end; def m166; end; def m167; end; def m168; end; def m169; end
  def m170; end; def m171; end; def m172; end; def m173; end; def m174; end; def m175; end; def m176; end; def m177; end; def m178; end; def m179; end
  def m180; end; def m181; end; def m182; end; def m183; end; def m184; end; def m185; end; def m186; end; def m187; end; def m188; end; def m189; end
  def m190; end; def m191; end; def m192; end; def m193; end; def m194; end; def m195; end; def m196; end; def m197; end; def m198; end; def m199; end
  def m200; end; def m201; end; def m202; end; def m203; end; def m204; end; def m205; end; def m206; end; def m207; end; def m208; end; def m209; end
  def m210; end; def m211; end; def m212; end; def m213; end; def m214; end; def m215; end; def m216; end; def m217; end; def m218; end; def m219; end
  def m220; end; def m221; end; def m222; end; def m223; end; def m224; end; def m225; end; def m226; end; def m227; end; def m228; end; def m229; end
  def m230; end; def m231; end; def m232; end; def m233; end; def m234; end; def m235; end; def m236; end; def m237; end; def m238; end; def m239; end
  def m240; end; def m241; end; def m242; end; def m243; end; def m244; end; def m245; end; def m246; end; def m247; end; def m248; end; def m249; end
  def m250; end; def m251; end; def m252; end; def m253; end; def m254; end; def m255; end; def m256; end; def m257; end; def m258; end; def m259; end
  def m260; end; def m261; end; def m262; end; def m263; end; def m264; end; def m265; end; def m266; end; def m267; end; def m268; end; def m269; end
  def m270; end; def m271; end; def m272; end; def m273; end; def m274; end; def m275; end; def m276; end; def m277; end; def m278; end; def m279; end
  def m280; end; def m281; end; def m282; end; def m283; end; def m284; end; def m285; end; def m286; end; def m287; end; def m288; end; def m289; end
  def m290; end; def m291; end; def m292; end; def m293; end; def m294; end; def m295; end; def m296; end; def m297; end; def m298; end; def m299; end
  def VIS.x = :pub
  def self.y = :self_pub
  def last = 1
end
MVIS = Object.new
module ManyFunctions
  module_function
  def m0; end; def m1; end; def m2; end; def m3; end; def m4; end; def m5; end; def m6; end; def m7; end; def m8; end; def m9; end
  def m10; end; def m11; end; def m12; end; def m13; end; def m14; end; def m15; end; def m16; end; def m17; end; def m18; end; def m19; end
  def m20; end; def m21; end; def m22; end; def m23; end; def m24; end; def m25; end; def m26; end; def m27; end; def m28; end; def m29; end
  def m30; end; def m31; end; def m32; end; def m33; end; def m34; end; def m35; end; def m36; end; def m37; end; def m38; end; def m39; end
  def m40; end; def m41; end; def m42; end; def m43; end; def m44; end; def m45; end; def m46; end; def m47; end; def m48; end; def m49; end
  def m50; end; def m51; end; def m52; end; def m53; end; def m54; end; def m55; end; def m56; end; def m57; end; def m58; end; def m59; end
  def m60; end; def m61; end; def m62; end; def m63; end; def m64; end; def m65; end; def m66; end; def m67; end; def m68; end; def m69; end
  def m70; end; def m71; end; def m72; end; def m73; end; def m74; end; def m75; end; def m76; end; def m77; end; def m78; end; def m79; end
  def m80; end; def m81; end; def m82; end; def m83; end; def m84; end; def m85; end; def m86; end; def m87; end; def m88; end; def m89; end
  def m90; end; def m91; end; def m92; end; def m93; end; def m94; end; def m95; end; def m96; end; def m97; end; def m98; end; def m99; end
  def m100; end; def m101; end; def m102; end; def m103; end; def m104; end; def m105; end; def m106; end; def m107; end; def m108; end; def m109; end
  def m110; end; def m111; end; def m112; end; def m113; end; def m114; end; def m115; end; def m116; end; def m117; end; def m118; end; def m119; end
  def m120; end; def m121; end; def m122; end; def m123; end; def m124; end; def m125; end; def m126; end; def m127; end; def m128; end; def m129; end
  def m130; end; def m131; end; def m132; end; def m133; end; def m134; end; def m135; end; def m136; end; def m137; end; def m138; end; def m139; end
  def m140; end; def m141; end; def m142; end; def m143; end; def m144; end; def m145; end; def m146; end; def m147; end; def m148; end; def m149; end
  def m150; end; def m151; end; def m152; end; def m153; end; def m154; end; def m155; end; def m156; end; def m157; end; def m158; end; def m159; end
  def m160; end; def m161; end; def m162; end; def m163; end; def m164; end; def m165; end; def m166; end; def m167; end; def m168; end; def m169; end
  def m170; end; def m171; end; def m172; end; def m173; end; def m174; end; def m175; end; def m176; end; def m177; end; def m178; end; def m179; end
  def m180; end; def m181; end; def m182; end; def m183; end; def m184; end; def m185; end; def m186; end; def m187; end; def m188; end; def m189; end
  def m190; end; def m191; end; def m192; end; def m193; end; def m194; end; def m195; end; def m196; end; def m197; end; def m198; end; def m199; end
  def m200; end; def m201; end; def m202; end; def m203; end; def m204; end; def m205; end; def m206; end; def m207; end; def m208; end; def m209; end
  def m210; end; def m211; end; def m212; end; def m213; end; def m214; end; def m215; end; def m216; end; def m217; end; def m218; end; def m219; end
  def m220; end; def m221; end; def m222; end; def m223; end; def m224; end; def m225; end; def m226; end; def m227; end; def m228; end; def m229; end
  def m230; end; def m231; end; def m232; end; def m233; end; def m234; end; def m235; end; def m236; end; def m237; end; def m238; end; def m239; end
  def m240; end; def m241; end; def m242; end; def m243; end; def m244; end; def m245; end; def m246; end; def m247; end; def m248; end; def m249; end
  def m250; end; def m251; end; def m252; end; def m253; end; def m254; end; def m255; end; def m256; end; def m257; end; def m258; end; def m259; end
  def m260; end; def m261; end; def m262; end; def m263; end; def m264; end; def m265; end; def m266; end; def m267; end; def m268; end; def m269; end
  def m270; end; def m271; end; def m272; end; def m273; end; def m274; end; def m275; end; def m276; end; def m277; end; def m278; end; def m279; end
  def m280; end; def m281; end; def m282; end; def m283; end; def m284; end; def m285; end; def m286; end; def m287; end; def m288; end; def m289; end
  def m290; end; def m291; end; def m292; end; def m293; end; def m294; end; def m295; end; def m296; end; def m297; end; def m298; end; def m299; end
  def MVIS.x = :pub
  def last = 2
end
class ManyPrivate
  def after = 3
end
t("object") { VIS.x }
t("self") { ManyPrivate.y }
t("private") { begin; ManyPrivate.new.last; rescue NoMethodError => e; e.name; end }
t("private list") { ManyPrivate.private_instance_methods(false).size }
t("later body") { ManyPrivate.new.after }
t("module_function object") { [MVIS.x, MVIS.singleton_methods] }
t("module_function") { [ManyFunctions.last, ManyFunctions.singleton_methods.size] }
