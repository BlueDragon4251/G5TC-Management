package org.g5tc.common

import android.app.Activity
import android.app.AlertDialog
import android.content.Context
import android.content.res.ColorStateList
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.graphics.drawable.StateListDrawable
import android.os.Build
import android.view.Gravity
import android.view.View
import android.view.WindowInsets
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

object Appearance {
    val modes=listOf("system","light","dark")
    fun mode(c:Context):String=c.getSharedPreferences("appearance",Context.MODE_PRIVATE)
        .getString("mode","dark")?.takeIf{it in modes}?:"dark"
    fun save(c:Context,mode:String){
        require(mode in modes)
        c.getSharedPreferences("appearance",Context.MODE_PRIVATE).edit().putString("mode",mode).apply()
    }
    fun isDark(c:Context)=when(mode(c)){
        "light"->false
        "dark"->true
        else->(c.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK)==Configuration.UI_MODE_NIGHT_YES
    }
    fun choose(a:Activity){
        AlertDialog.Builder(a).setTitle("Darstellung")
            .setSingleChoiceItems(arrayOf("Systemeinstellung","Hell","Dunkel"),modes.indexOf(mode(a))){d,i->
                d.dismiss()
                if(mode(a)!=modes[i]){save(a,modes[i]);a.recreate()}
            }.setNegativeButton("Schließen",null).show()
    }
}

/** BlueIT website palette: ink #050816, panel #0b1020, cyan #38bdf8, primary #0ea5e9.
 * Native Android adaptation with a light variant, compact radius and accessibility contrast.
 */
class BlueUi(private val activity:Activity,val dark:Boolean){
    private fun color(s:String)=Color.parseColor(s)
    val bg=color(if(dark)"#050816" else "#F1F5F9")
    val ink=color(if(dark)"#F8FAFC" else "#0F172A")
    val muted=color(if(dark)"#94A3B8" else "#475569")
    val accent=color(if(dark)"#38BDF8" else "#0369A1")
    val success=color(if(dark)"#6EE7B7" else "#047857")
    val warning=color(if(dark)"#FCD34D" else "#92400E")
    val danger=color(if(dark)"#FDA4AF" else "#9F1239")
    private val surface=color(if(dark)"#0B1020" else "#FFFFFF")
    private val border=color(if(dark)"#28384B" else "#CBD5E1")
    private val focusBorder=color(if(dark)"#25536D" else "#7DD3FC")
    private val primary=color(if(dark)"#38BDF8" else "#0369A1")
    private val primaryText=color(if(dark)"#071322" else "#FFFFFF")
    private val secondary=color(if(dark)"#10243A" else "#E0F2FE")
    private val disabled=color(if(dark)"#182234" else "#E2E8F0")
    private val disabledText=color(if(dark)"#8190A6" else "#64748B")
    fun dp(n:Int)=(n*activity.resources.displayMetrics.density+.5f).toInt()
    private fun shape(fill:Int,radius:Int=8,stroke:Int?=null)=GradientDrawable().apply{
        setColor(fill);cornerRadius=dp(radius).toFloat()
        if(stroke!=null)setStroke(dp(1),stroke)
    }
    fun label(s:String,size:Float,c:Int=ink,bold:Boolean=false)=TextView(activity).apply{
        text=s;textSize=size;setTextColor(c)
        if(bold)setTypeface(Typeface.create("sans-serif-medium",Typeface.NORMAL))
        setLineSpacing(dp(2).toFloat(),1f)
    }
    fun brand(s:String)=label(s,11f,accent,true).apply{letterSpacing=.15f}
    fun column()=LinearLayout(activity).apply{orientation=LinearLayout.VERTICAL}
    fun card(highlight:Boolean=false)=column().apply{
        background=if(highlight&&dark)GradientDrawable(GradientDrawable.Orientation.TL_BR,intArrayOf(color("#10283F"),surface)).apply{
            cornerRadius=dp(12).toFloat();setStroke(dp(1),focusBorder)
        }else shape(surface,12,if(highlight)focusBorder else border)
        setPadding(dp(16),dp(16),dp(16),dp(16))
    }
    fun add(parent:LinearLayout,v:View,top:Int=10){
        parent.addView(v,LinearLayout.LayoutParams(-1,-2).apply{topMargin=dp(top)})
    }
    fun button(s:String,primary:Boolean=false,danger:Boolean=false,click:()->Unit)=Button(activity).apply{
        text=s;isAllCaps=false;textSize=14f
        minHeight=dp(48);minimumHeight=dp(48)
        setPadding(dp(12),dp(10),dp(12),dp(10))
        stateListAnimator=null;elevation=0f
        val normalText=if(danger)this@BlueUi.danger else if(primary)primaryText else accent
        setTextColor(ColorStateList(arrayOf(intArrayOf(-android.R.attr.state_enabled),intArrayOf()),intArrayOf(disabledText,normalText)))
        val states=StateListDrawable().apply{
            addState(intArrayOf(-android.R.attr.state_enabled),shape(disabled))
            val fill=if(danger)color(if(dark)"#281524" else "#FFF1F2") else if(primary)this@BlueUi.primary else secondary
            val outline=if(danger)this@BlueUi.danger else if(primary)null else focusBorder
            addState(intArrayOf(),shape(fill,8,outline))
        }
        background=RippleDrawable(ColorStateList.valueOf(if(dark)0x33FFFFFF else 0x22155E94),states,shape(Color.WHITE))
        setOnClickListener{click()}
    }
    fun tabs(labels:List<String>,selected:Int,choose:(Int)->Unit)=LinearLayout(activity).apply{
        orientation=LinearLayout.HORIZONTAL;gravity=Gravity.CENTER_VERTICAL
        labels.forEachIndexed{i,s->
            val tab=button(s,i==selected){choose(i)}
            if(labels.size>=5){tab.textSize=12f;tab.setPadding(dp(3),dp(10),dp(3),dp(10));tab.minWidth=0;tab.minimumWidth=0}
            addView(tab,LinearLayout.LayoutParams(0,-2,1f).apply{if(i>0)marginStart=dp(if(labels.size>=5)4 else 6)})
        }
    }
    @Suppress("DEPRECATION")
    fun root():LinearLayout{
        activity.window.statusBarColor=Color.TRANSPARENT
        activity.window.navigationBarColor=Color.TRANSPARENT
        activity.window.decorView.systemUiVisibility=View.SYSTEM_UI_FLAG_LAYOUT_STABLE or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION or
            (if(dark)0 else View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR)
        if(Build.VERSION.SDK_INT>=29){activity.window.isStatusBarContrastEnforced=false;activity.window.isNavigationBarContrastEnforced=false}
        val outer=ScrollView(activity).apply{
            isFillViewport=true;clipToPadding=true
            background=if(dark)GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM,intArrayOf(bg,color("#08111F"),bg)) else shape(bg,0)
        }
        val inner=column().apply{setPadding(dp(20),dp(20),dp(20),dp(20))}
        outer.addView(inner)
        outer.setOnApplyWindowInsetsListener{_,insets->
            if(Build.VERSION.SDK_INT>=30){
                val bars=insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
                outer.setPadding(bars.left,bars.top,bars.right,bars.bottom)
            }else outer.setPadding(insets.systemWindowInsetLeft,insets.systemWindowInsetTop,insets.systemWindowInsetRight,insets.systemWindowInsetBottom)
            insets
        }
        activity.setContentView(outer);outer.requestApplyInsets()
        return inner
    }
}
