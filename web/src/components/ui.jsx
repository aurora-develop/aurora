import React from 'react'
import * as DialogPrimitive from '@radix-ui/react-dialog'
import * as TabsPrimitive from '@radix-ui/react-tabs'
import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu'
import { cva } from 'class-variance-authority'
import { clsx } from 'clsx'
import { twMerge } from 'tailwind-merge'
import { X } from 'lucide-react'

export const cn = (...args) => twMerge(clsx(args))
const buttonVariants = cva('ui-button', {
  variants: { variant: { default:'ui-button-primary', secondary:'ui-button-secondary', ghost:'ui-button-ghost', outline:'ui-button-outline', destructive:'ui-button-danger' },
    size: { default:'ui-button-md', sm:'ui-button-sm', icon:'ui-button-icon' } },
  defaultVariants: { variant:'default', size:'default' },
})
export const Button = React.forwardRef(({className='',variant,size,...props},ref) =>
  <button ref={ref} className={cn(buttonVariants({variant,size}),className)} {...props}/>)
Button.displayName='Button'
export const Input = React.forwardRef(({className='',...props},ref)=><input ref={ref} className={cn('ui-input',className)} {...props}/>)
Input.displayName='Input'
export const Textarea = React.forwardRef(({className='',...props},ref)=><textarea ref={ref} className={cn('ui-textarea',className)} {...props}/>)
Textarea.displayName='Textarea'
export const Badge = ({className='',tone='subtle',...props})=><span className={cn('ui-badge',`ui-badge-${tone}`,className)} {...props}/>
export const Tabs = TabsPrimitive.Root
export const TabsList = ({className='',...props})=><TabsPrimitive.List className={cn('ui-tabs-list',className)} {...props}/>
export const TabsTrigger = ({className='',...props})=><TabsPrimitive.Trigger className={cn('ui-tabs-trigger',className)} {...props}/>
export const TabsContent = ({className='',...props})=><TabsPrimitive.Content className={cn('ui-tabs-content',className)} {...props}/>
export const Dialog = DialogPrimitive.Root
export const DialogTrigger = DialogPrimitive.Trigger
export const DialogTitle = DialogPrimitive.Title
export const DialogDescription = DialogPrimitive.Description
export const DialogClose = DialogPrimitive.Close
export const DialogContent = React.forwardRef(({className='',children,...props},ref)=><DialogPrimitive.Portal>
  <DialogPrimitive.Overlay className="dialog-overlay"/>
  <DialogPrimitive.Content ref={ref} className={cn('dialog-content',className)} {...props}>
    {children}<DialogPrimitive.Close className="dialog-x" aria-label="بستن"><X size={18}/></DialogPrimitive.Close>
  </DialogPrimitive.Content>
</DialogPrimitive.Portal>)
DialogContent.displayName='DialogContent'
export const Dropdown = DropdownPrimitive.Root
export const DropdownTrigger = DropdownPrimitive.Trigger
export const DropdownContent = ({className='',...props})=><DropdownPrimitive.Portal><DropdownPrimitive.Content sideOffset={10} align="start" className={cn('dropdown-content',className)} {...props}/></DropdownPrimitive.Portal>
export const DropdownItem = ({className='',...props})=><DropdownPrimitive.Item className={cn('dropdown-item',className)} {...props}/>
export const DropdownSeparator = ()=><DropdownPrimitive.Separator className="dropdown-separator"/>
