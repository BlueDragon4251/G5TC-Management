package org.g5tc.homeprotect

import android.app.Activity
import android.content.Context
import android.content.res.ColorStateList
import android.content.res.Configuration
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.graphics.drawable.StateListDrawable
import android.os.Build
import android.view.View
import android.view.WindowInsets
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView

object Appearance {
    val modes = listOf("system","light","dark")
    fun mode(c: Context): String =
        c.getSharedPreferences("appearance",Context.MODE_PRIVATE).getString("mode","system")
            ?.takeIf { it in modes } ?: "system"
    fun save(c: Context, mode: String) {
        require(mode in modes)
        c.getSharedPreferences("appearance",Context.MODE_PRIVATE).edit().putString("mode",mode).apply()
    }
    fun isDark(c: Context): Boolean = when(mode(c)) {
        "light" -> false
        "dark" -> true
        else -> c.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK == Configuration.UI_MODE_NIGHT_YES
    }
}

/** Companion-only appearance; does not change the Master UI or network protocol. */
class ProtectUi(private val activity: Activity, val dark: Boolean) {
    private fun color(s: String) = Color.parseColor(s)
    val bg= color(if(dark) "#101716" else "#F7FAF8")
    val ink= color(if(dark) "#E5F0EC" else "#172B27")
    val muted= color(if(dark) "#ACBDB7" else "#4B625B")
    val accent= color(if(dark) "#83D7BC" else "#155E54")
    val warning= color(if(dark) "#F2C27B" else "#86520B")
    private val surface= color(if(dark) "#1A2925" else "#E7F1EB")
    private val border= color(if(dark) "#426158" else "#C7D9D0")
    private val primaryText=color(if(dark) "#12352A" else "#FFFFFF")
    private val disabled=color(if(dark) "#25342F" else "#E4EAE7")
    private val disabledText=color(if(dark) "#899A93" else "#667971")
    fun dp(n:Int)=(n*activity.resources.displayMetrics.density+.5f).toInt()
    private fun shape(fill:Int, radius:Int, stroke:Int?=null)=GradientDrawable().apply {
        setColor(fill);cornerRadius=dp(radius).toFloat()
        if(stroke!=null)setStroke(dp(1),stroke)
    }
    fun label(s:String,size:Float,c:Int=ink,bold:Boolean=false)=TextView(activity).apply{
        text=s;textSize=size;setTextColor(c)
        if(bold)setTypeface(typeface,Typeface.BOLD)
    }
    fun column()=LinearLayout(activity).apply{orientation=LinearLayout.VERTICAL}
    fun card()=column().apply{
        background=shape(surface,24)
        setPadding(dp(22),dp(22),dp(22),dp(22))
    }
    fun add(parent:LinearLayout,v:View,top:Int=10){
        parent.addView(v,LinearLayout.LayoutParams(-1,-2).apply{topMargin=dp(top)})
    }
    fun button(s:String,primary:Boolean,click:()->Unit)=Button(activity).apply {
        text=s;isAllCaps=false;textSize=15f
        minHeight=dp(52);minimumHeight=dp(52)
        setPadding(dp(16),dp(12),dp(16),dp(12))
        stateListAnimator=null
        elevation=0f
        val normalText=if(primary)primaryText else accent
        setTextColor(ColorStateList(arrayOf(intArrayOf(-android.R.attr.state_enabled),intArrayOf()),intArrayOf(disabledText,normalText)))
        val states=StateListDrawable().apply{
            addState(intArrayOf(-android.R.attr.state_enabled),shape(disabled,16))
            addState(intArrayOf(),shape(if(primary)accent else bg,16,if(primary)null else border))
        }
        background=RippleDrawable(ColorStateList.valueOf(if(dark)0x33FFFFFF else 0x22155E54),states,shape(Color.WHITE,16))
        setOnClickListener{click()}
    }
    @Suppress("DEPRECATION")
    fun root():LinearLayout {
        // Explicit edge-to-edge + real system-bar insets, including API 35.
        activity.window.statusBarColor=Color.TRANSPARENT
        activity.window.navigationBarColor=Color.TRANSPARENT
        activity.window.decorView.systemUiVisibility=
            View.SYSTEM_UI_FLAG_LAYOUT_STABLE or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION or
            (if(dark)0 else View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR)
        if(Build.VERSION.SDK_INT>=29){
            activity.window.isStatusBarContrastEnforced=false
            activity.window.isNavigationBarContrastEnforced=false
        }
        val outer=ScrollView(activity).apply{isFillViewport=true;setBackgroundColor(bg);clipToPadding=false}
        val inner=column().apply{setPadding(dp(20),dp(24),dp(20),dp(24))}
        outer.addView(inner)
        outer.setOnApplyWindowInsetsListener { _,insets ->
            if(Build.VERSION.SDK_INT>=30){
                val bars=insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
                inner.setPadding(dp(20)+bars.left,dp(24)+bars.top,dp(20)+bars.right,dp(24)+bars.bottom)
            }else{
                inner.setPadding(dp(20)+insets.systemWindowInsetLeft,dp(24)+insets.systemWindowInsetTop,
                    dp(20)+insets.systemWindowInsetRight,dp(24)+insets.systemWindowInsetBottom)
            }
            insets
        }
        activity.setContentView(outer)
        outer.requestApplyInsets()
        return inner
    }
}
